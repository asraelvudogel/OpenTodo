package vault

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTaskNotesOnlyCRUD(t *testing.T) {
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	if err := os.Mkdir(filepath.Join(dir, "Tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	f := &fake{log: task("server-task", "Server task", "", nil)}
	run := func(dry bool) *Report {
		t.Helper()
		rep, err := Sync(context.Background(), Options{Dir: dir, State: st, Transport: f, Loc: time.UTC, TaskNotesOnly: true, MaxDeletes: 5, DryRun: dry})
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	run(false)
	entries, err := os.ReadDir(filepath.Join(dir, "Tasks"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v err %v", entries, err)
	}
	p := filepath.Join(dir, "Tasks", entries[0].Name())
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "Server task") || ParseFront(string(b)).str(keyID) != "server-task" {
		t.Fatalf("unexpected note: %s", b)
	}
	if _, err = os.Stat(filepath.Join(dir, "Inbox.md")); !os.IsNotExist(err) {
		t.Fatal("generated a project file")
	}
	// Re-open from persisted state, preserving an unknown property.
	st, err = LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "---\n", "---\ncustom: '[ordinary link]' # preserve me\n", 1)
	text = strings.Replace(text, "Server task", "Edited task", 1)
	if err = os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	run(false)
	if fieldsSent(f, "server-task")["title"] != `"Edited task"` {
		t.Fatalf("missing title op: %v", f.received)
	}
	b, _ = os.ReadFile(p)
	if !strings.Contains(string(b), "# preserve me") {
		t.Fatal("unknown field changed")
	}
	st, err = LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(p); err != nil {
		t.Fatal(err)
	}
	run(false)
	if fieldsSent(f, "server-task")["deleted_at"] == "" {
		t.Fatal("missing deletion op")
	}
}

type testDAV struct {
	files   map[string]davFile
	version int
	writes  int
	fail    bool
}

func (d *testDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if user, pass, ok := r.BasicAuth(); !ok || user != "user" || pass != "pass" {
		w.WriteHeader(401)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/Tasks/")
	switch r.Method {
	case "PROPFIND":
		if p != "" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(207)
		fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/Tasks/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
		for n, f := range d.files {
			fmt.Fprint(w, "<d:response><d:href>/Tasks/")
			xml.EscapeText(w, []byte(n))
			fmt.Fprint(w, "</d:href><d:propstat><d:prop><d:resourcetype/><d:getetag>")
			xml.EscapeText(w, []byte(f.ETag))
			fmt.Fprint(w, "</d:getetag></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>")
		}
		fmt.Fprint(w, "</d:multistatus>")
	case "GET":
		f, ok := d.files[p]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("ETag", f.ETag)
		w.Write(f.Data)
	case "PUT", "DELETE":
		if d.fail {
			w.WriteHeader(503)
			return
		}
		f, ok := d.files[p]
		if ok && r.Header.Get("If-Match") != f.ETag || !ok && r.Header.Get("If-None-Match") != "*" {
			w.WriteHeader(412)
			return
		}
		d.writes++
		if r.Method == "DELETE" {
			delete(d.files, p)
			w.WriteHeader(204)
			return
		}
		body, _ := io.ReadAll(r.Body)
		d.version++
		d.files[p] = davFile{fmt.Sprintf("\"v%d\"", d.version), body}
		w.WriteHeader(201)
	default:
		w.WriteHeader(405)
	}
}

func TestDAVDryRunRecoveryAndConflict(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"Existing.md": {ETag: `"old"`, Data: []byte("---\ntitle: Existing\ntags: [task]\n---\n")}}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	ctx := context.Background()
	f := &fake{log: task("remote", "From app", "", nil)}
	data := t.TempDir()
	opt := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: data, Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, MaxDeletes: 5, DryRun: true}}
	if _, err := SyncDAV(ctx, opt); err != nil {
		t.Fatal(err)
	}
	if d.writes != 0 || len(f.received) != 0 {
		t.Fatal("dry run wrote")
	}
	if _, err := os.Stat(StatePath(data)); !os.IsNotExist(err) {
		t.Fatal("dry run persisted state")
	}
	opt.Sync.DryRun = false
	d.fail = true
	if _, err := SyncDAV(ctx, opt); err == nil {
		t.Fatal("expected write failure")
	}
	if _, err := os.Stat(filepath.Join(data, "pending.json")); err != nil {
		t.Fatal(err)
	}
	sent := len(f.received)
	d.fail = false
	if _, err := SyncDAV(ctx, opt); err != nil {
		t.Fatal(err)
	}
	if len(d.files) != 2 || len(f.received) != sent {
		t.Fatalf("duplicate task or ops after retry: %d files, %d/%d ops", len(d.files), len(f.received), sent)
	}
	var chosen string
	for p, file := range d.files {
		if ParseFront(string(file.Data)).str(keyID) == "remote" {
			chosen = p
		}
	}
	if chosen == "" {
		t.Fatal("missing generated TaskNote")
	}
	old := d.files[chosen]
	modified := []byte("new content")
	d.files[chosen] = davFile{ETag: `"other"`, Data: []byte("concurrent edit")}
	if err := applyDAVMutation(ctx, opt.DAV, davMutation{Path: chosen, Before: &old, After: &modified}); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	if string(d.files[chosen].Data) != "concurrent edit" {
		t.Fatal("lost edit")
	}
}

func TestTaskNotesCustomAndDeletionGuard(t *testing.T) {
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	if err := os.Mkdir(filepath.Join(dir, "Tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	settings := []byte(`{"taskIdentificationMethod":"property","taskPropertyName":"kind","taskPropertyValue":"todo","fieldMapping":{"title":"name","status":"state"},"customStatuses":[{"value":"active"},{"value":"closed","isCompleted":true}],"defaultTaskStatus":"active"}`)
	if err := writeAtomic(filepath.Join(dir, tnSettingsFile), settings); err != nil {
		t.Fatal(err)
	}
	f := &fake{log: task("server-task", "Custom", "", nil)}
	o := Options{Dir: dir, State: st, Transport: f, Loc: time.UTC, TaskNotesOnly: true, MaxDeletes: 0}
	if _, err := Sync(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "Tasks", "Custom.md"))
	if err != nil {
		t.Fatal(err)
	}
	front := ParseFront(string(b))
	if front.str("kind") != "todo" || front.str("name") != "Custom" || front.str("state") != "active" {
		t.Fatalf("incorrect custom mapping: %s", b)
	}
	if err = os.Remove(filepath.Join(dir, "Tasks", "Custom.md")); err != nil {
		t.Fatal(err)
	}
	o.State = nil
	if _, err = Sync(context.Background(), o); err == nil {
		t.Fatal("deletion should be blocked")
	}
	if fieldsSent(f, "server-task")["deleted_at"] != "" {
		t.Fatal("deletion op escaped guard")
	}
}

func TestDAVWithOpenTodoServer(t *testing.T) {
	s := newServer(t)
	appID := s.create("tasks", map[string]any{"title": "App task"})
	d := &testDAV{files: map[string]davFile{"Vault.md": {ETag: `"initial"`, Data: []byte("---\ntitle: Vault task\nstatus: open\ntags: [task]\ncustom: keep\n---\n")}}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: s.url, UserID: s.user, Sync: Options{Transport: &HTTPTransport{URL: s.url, Token: s.token}, Loc: time.UTC, MaxDeletes: 5}}
	run := func() {
		t.Helper()
		if _, err := SyncDAV(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	}
	run()
	vaultID := ParseFront(string(d.files["Vault.md"].Data)).str(keyID)
	if vaultID == "" || s.get("tasks", vaultID)["title"] != "Vault task" {
		t.Fatal("failed to import vault task")
	}
	if ParseFront(string(d.files["App task.md"].Data)).str(keyID) != appID {
		t.Fatal("failed to export app task")
	}
	s.do("PATCH", "/api/v1/tasks/"+appID, map[string]any{"title": "Renamed in app"})
	f := d.files["Vault.md"]
	f.Data = []byte(strings.Replace(string(f.Data), "Vault task", "Renamed in vault", 1))
	f.ETag = `"edited"`
	d.files["Vault.md"] = f
	run()
	if s.get("tasks", vaultID)["title"] != "Renamed in vault" || ParseFront(string(d.files["App task.md"].Data)).str("title") != "Renamed in app" {
		t.Fatal("bidirectional update failed")
	}
	if !strings.Contains(string(d.files["Vault.md"].Data), "custom: keep") {
		t.Fatal("unknown field lost")
	}
	delete(d.files, "Vault.md")
	s.do("DELETE", "/api/v1/tasks/"+appID, nil)
	run()
	if _, ok := d.files["App task.md"]; ok {
		t.Fatal("app deletion did not reach DAV")
	}
	st, err := LoadState(o.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Store.Get("task", vaultID).Live() {
		t.Fatal("DAV deletion did not reach app")
	}
}
