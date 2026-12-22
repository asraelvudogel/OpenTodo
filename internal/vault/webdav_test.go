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
	files            map[string]davFile
	version          int
	writes           int
	fail             bool
	getTag           func(string) string
	depthZeroTag     func(string) string
	listingTag       func(string) string
	locked           map[string]bool
	mutationAttempts map[string]int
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
			f, ok := d.files[p]
			if !ok || r.Header.Get("Depth") != "0" {
				w.WriteHeader(404)
				return
			}
			tag := f.ETag
			if d.depthZeroTag != nil {
				tag = d.depthZeroTag(tag)
			}
			w.WriteHeader(207)
			fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>`)
			xml.EscapeText(w, []byte(r.URL.EscapedPath()))
			fmt.Fprint(w, `</d:href><d:propstat><d:prop><d:resourcetype/><d:getetag>`)
			xml.EscapeText(w, []byte(tag))
			fmt.Fprint(w, `</d:getetag></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`)
			return
		}
		w.WriteHeader(207)
		fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/Tasks/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
		for n, f := range d.files {
			fmt.Fprint(w, "<d:response><d:href>/Tasks/")
			xml.EscapeText(w, []byte(n))
			fmt.Fprint(w, "</d:href><d:propstat><d:prop><d:resourcetype/><d:getetag>")
			tag := f.ETag
			if d.listingTag != nil {
				tag = d.listingTag(tag)
			}
			xml.EscapeText(w, []byte(tag))
			fmt.Fprint(w, "</d:getetag></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>")
		}
		fmt.Fprint(w, "</d:multistatus>")
	case "GET":
		f, ok := d.files[p]
		if !ok {
			w.WriteHeader(404)
			return
		}
		tag := f.ETag
		if d.getTag != nil {
			tag = d.getTag(tag)
		}
		if tag != "" {
			w.Header().Set("ETag", tag)
		}
		w.Write(f.Data)
	case "PUT", "DELETE":
		if d.mutationAttempts != nil {
			d.mutationAttempts[p]++
		}
		if d.locked[p] {
			w.WriteHeader(423)
			return
		}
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

func TestDAVSettingsWeakOrMissingETag(t *testing.T) {
	for _, tag := range []string{`W/"config"`, ""} {
		t.Run(tag, func(t *testing.T) {
			d := &testDAV{files: map[string]davFile{}}
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept-Encoding") != "identity" || !strings.Contains(r.Header.Get("Cache-Control"), "no-transform") {
					t.Error("missing identity/no-transform request")
				}
				if r.URL.Path == "/settings.json" {
					if r.Method != "GET" {
						t.Errorf("settings mutated: %s", r.Method)
						w.WriteHeader(405)
						return
					}
					if tag != "" {
						w.Header().Set("ETag", tag)
					}
					fmt.Fprint(w, `{}`)
					return
				}
				d.ServeHTTP(w, r)
			}))
			defer hs.Close()
			f := &fake{log: task("server-task", "Server task", "", nil)}
			o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", SettingsURL: hs.URL + "/settings.json", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, DryRun: true}}
			if _, err := SyncDAV(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if len(f.received) != 0 || d.writes != 0 {
				t.Fatal("dry run wrote")
			}
			o.Sync.DryRun = false
			if _, err := SyncDAV(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if d.writes != 1 {
				t.Fatalf("expected one new task write, got %d", d.writes)
			}
		})
	}
}

func TestDAVWeakGETStrongDAVValidator(t *testing.T) {
	for _, weak := range []string{`W/"proxy"`, ""} {
		t.Run(weak, func(t *testing.T) {
			d := &testDAV{files: map[string]davFile{"A.md": {ETag: `"original"`, Data: []byte("original")}}, getTag: func(string) string { return weak }}
			hs := httptest.NewServer(d)
			defer hs.Close()
			dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
			ctx := context.Background()
			s, err := dav.snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			before := s["A.md"]
			if before.ETag != `"original"` {
				t.Fatalf("strong validator was not confirmed: %q", before.ETag)
			}
			after := []byte("updated")
			if err := applyDAVMutation(ctx, dav, davMutation{Path: "A.md", Before: &before, After: &after}); err != nil {
				t.Fatal(err)
			}
			s, err = dav.snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			before = s["A.md"]
			if err := applyDAVMutation(ctx, dav, davMutation{Path: "A.md", Before: &before}); err != nil {
				t.Fatal(err)
			}
			if d.writes != 2 {
				t.Fatalf("expected conditional update and deletion: %d", d.writes)
			}
		})
	}
}

func TestDAVWeakOrMissingValidatorBlocksMutations(t *testing.T) {
	for _, tag := range []string{`W/"old"`, "", `"one", "two"`} {
		t.Run(tag, func(t *testing.T) {
			d := &testDAV{files: map[string]davFile{"A.md": {ETag: tag, Data: []byte("original")}}}
			hs := httptest.NewServer(d)
			defer hs.Close()
			dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
			ctx := context.Background()
			s, err := dav.snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			before := s["A.md"]
			if string(before.Data) != "original" {
				t.Fatal("weak/missing tag prevented read")
			}
			after := []byte("updated")
			for _, mutation := range []davMutation{{Path: "A.md", Before: &before, After: &after}, {Path: "A.md", Before: &before}} {
				if err := applyDAVMutation(ctx, dav, mutation); err == nil || !strings.Contains(err.Error(), "strong ETag") {
					t.Fatalf("unsafe mutation accepted: %v", err)
				}
			}
			if d.writes != 0 {
				t.Fatal("weak/missing tag reached write endpoint")
			}
		})
	}
}

func TestDAVValidatorChangedDuringFallback(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {ETag: `"original"`, Data: []byte("original")}}, getTag: func(string) string { return `W/"proxy"` }, depthZeroTag: func(string) string { return `"changed"` }}
	hs := httptest.NewServer(d)
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
	if _, err := dav.snapshot(context.Background()); err == nil || !strings.Contains(err.Error(), "changed during inventory") {
		t.Fatalf("changed validator accepted: %v", err)
	}
	before := d.files["A.md"]
	after := []byte("updated")
	if err := applyDAVMutation(context.Background(), dav, davMutation{Path: "A.md", Before: &before, After: &after}); err == nil {
		t.Fatal("changed validator allowed write")
	}
	if d.writes != 0 {
		t.Fatal("unexpected writes")
	}
}

func TestDAVHTTPErrorIncludesMethodPathStatus(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		fmt.Fprint(w, "private error body")
	}))
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/My%20Tasks/", SettingsURL: hs.URL + "/settings.json", Username: "privateuser", Password: "privatepassword", allowHTTP: true}
	for _, check := range []struct {
		run      func() error
		expected string
	}{
		{func() error { _, err := dav.snapshot(context.Background()); return err }, "PROPFIND /My%20Tasks/: HTTP 404"},
		{func() error { _, err := dav.settings(context.Background()); return err }, "GET /settings.json: configured TaskNotes settings file not found (HTTP 404)"},
	} {
		err := check.run()
		if err == nil || !strings.Contains(err.Error(), check.expected) || strings.Contains(err.Error(), "private") {
			t.Fatalf("wrong diagnostic: %v", err)
		}
	}
}

func TestDAVUnconfirmedFallbackIsReadOnly(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {ETag: `"old"`, Data: []byte("original")}}, getTag: func(string) string { return `W/"proxy"` }, depthZeroTag: func(string) string { return "" }}
	hs := httptest.NewServer(d)
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
	ctx := context.Background()
	s, err := dav.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strongETag(s["A.md"].ETag) {
		t.Fatal("unconfirmed DAV validator was promoted")
	}
	before := d.files["A.md"]
	after := []byte("updated")
	if err := applyDAVMutation(ctx, dav, davMutation{Path: "A.md", Before: &before, After: &after}); err == nil {
		t.Fatal("missing current strong ETag allowed write")
	}
	if d.writes != 0 {
		t.Fatal("unexpected writes")
	}
}

func TestDAVConditionalWriteFailure(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {ETag: `"old"`, Data: []byte("original")}}}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			if r.Header.Get("If-Match") != `"old"` {
				t.Errorf("missing strong conditional header")
			}
			w.WriteHeader(412)
			return
		}
		d.ServeHTTP(w, r)
	}))
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
	before := d.files["A.md"]
	after := []byte("updated")
	err := applyDAVMutation(context.Background(), dav, davMutation{Path: "A.md", Before: &before, After: &after})
	if err == nil || !strings.Contains(err.Error(), "PUT /Tasks/A.md: HTTP 412") {
		t.Fatalf("expected conditional failure, got %v", err)
	}
	if string(d.files["A.md"].Data) != "original" {
		t.Fatal("write conflict lost original")
	}
}

func TestDAVStaleListingRevalidatedWithoutWeakeningMutation(t *testing.T) {
	d := &testDAV{files: map[string]davFile{}, listingTag: func(string) string { return `"old"` }}
	for i := 0; i < 153; i++ {
		d.files[fmt.Sprintf("Task-%03d.md", i)] = davFile{`"current"`, []byte("current")}
	}
	hs := httptest.NewServer(d)
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
	snap, err := dav.snapshot(context.Background())
	if err != nil || len(snap) != 153 || snap["Task-000.md"].ETag != `"current"` {
		t.Fatalf("inventory: %d %v", len(snap), err)
	}
	before := davFile{`"old"`, []byte("current")}
	after := []byte("overwrite")
	if err := applyDAVMutation(context.Background(), dav, davMutation{Path: "Task-000.md", Before: &before, After: &after}); err == nil || d.writes != 0 {
		t.Fatal("stale validator allowed write")
	}
}

func TestDAVInventoryUnstableRevalidation(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {`"current"`, []byte("current")}}, listingTag: func(string) string { return `"old"` }}
	calls := 0
	d.depthZeroTag = func(string) string {
		calls++
		if calls%2 == 0 {
			return `"racing"`
		}
		return `"current"`
	}
	hs := httptest.NewServer(d)
	defer hs.Close()
	dav := DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}
	_, err := dav.snapshot(context.Background())
	if err == nil || !strings.Contains(err.Error(), "revalidation failed") || !strings.Contains(err.Error(), "racing") || calls != 4 {
		t.Fatalf("expected bounded error with diagnostics: %v calls=%d", err, calls)
	}
}
