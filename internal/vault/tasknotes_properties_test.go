package vault

import (
	"context"
	"github.com/OpenTodoApp/opentodo/internal/store/storetest"
	nativesync "github.com/OpenTodoApp/opentodo/internal/sync"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeWikiLinks(t *testing.T) {
	raw := "[[Harmonies]] [[Spiele/Harmonies#^abc|Brettspiel]]\n\x60[[Code]]\x60\n![[Bild.png]]\n"
	got := convertWikiBody(raw, "Mein Vault", false)
	if !strings.Contains(got, "obsidian://open?vault=Mein%20Vault&file=Spiele%2FHarmonies%23%5Eabc") {
		t.Fatal(got)
	}
	if back := convertWikiBody(got, "Mein Vault", true); back != raw {
		t.Fatalf("round trip: %q", back)
	}
	if !strings.Contains(convertWikiBody(got, "Other", true), "obsidian://") {
		t.Fatal("converted another vault")
	}
}
func TestBridgePropertiesCRUD(t *testing.T) {
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	folder := filepath.Join(dir, "Tasks")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name+".md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("A", "---\ntitle: A\ntags: [task, ordinary, status/custom]\nstatus: in-progress\ncontexts: [Home]\nprojects: ['[[Main Project]]', '[[Other]]']\ncustom: keep\n---\n[[Harmonies]]\n")
	write("B", "---\ntitle: B\ntags: [task]\nprojects: ['[[A]]']\nblockedBy:\n  - uid: '[[A]]'\n    reltype: FINISHTOSTART\n---\n")
	f := &fake{}
	run := func() *Report {
		t.Helper()
		rep, err := Sync(context.Background(), Options{Dir: dir, State: st, Transport: f, Loc: time.UTC, TaskNotesOnly: true, MaxDeletes: 5, ObsidianVaultName: "Test Vault"})
		if err != nil {
			t.Fatal(err)
		}
		var e error
		st, e = LoadState(dir)
		if e != nil {
			t.Fatal(e)
		}
		return rep
	}
	rep := run()
	if rep.Created != 2 {
		t.Fatalf("created: %+v", rep)
	}
	a, b := "", ""
	for id, p := range st.TaskNotes.Notes {
		if p == "A.md" {
			a = id
		}
		if p == "B.md" {
			b = id
		}
	}
	ar, br := st.Store.Get("task", a), st.Store.Get("task", b)
	if ar.Str("project_id") == "" || br.Str("parent_id") != a || br.Str("project_id") != ar.Str("project_id") || !containsString(br.Strs("blocked_by"), a) {
		t.Fatalf("relationships a=%v b=%v", ar, br)
	}
	if !strings.Contains(ar.Str("description"), "obsidian://open?") {
		t.Fatal(ar.Str("description"))
	}
	var labels []string
	for _, lid := range ar.Strs("labels") {
		labels = append(labels, st.Store.Get("label", lid).Str("name"))
	}
	for _, want := range []string{"status/in-progress", "context/home", "ordinary", "tag/status/custom", "project/other"} {
		if !containsString(labels, want) {
			t.Fatalf("missing %s: %v", want, labels)
		}
	}
	data, _ := os.ReadFile(filepath.Join(folder, "A.md"))
	if !strings.Contains(string(data), "custom: keep") || !strings.Contains(string(data), "[[Harmonies]]") {
		t.Fatal(string(data))
	}
	rep = run()
	if rep.Created != 0 || rep.Updated != 0 || rep.Written != 0 {
		t.Fatalf("not stable: %+v", rep)
	}
	// A native status removal and context replacement changes only mapped properties.
	var newLabels []string
	for _, lid := range ar.Strs("labels") {
		if st.Store.Get("label", lid).Str("name") != "status/in-progress" && st.Store.Get("label", lid).Str("name") != "context/home" {
			newLabels = append(newLabels, lid)
		}
	}
	// Use fake fixture's external op helper through its log.
	f.log = append(f.log, Op{ID: "label-new", Entity: "label", EntityID: "work", Field: "name", Value: jsonOf("context/work"), TS: time.Now().Add(time.Hour).UnixMilli(), Device: "other"}, Op{ID: "set-labels", Entity: "task", EntityID: a, Field: "labels", Value: jsonOf(append(newLabels, "work")), TS: time.Now().Add(time.Hour).UnixMilli(), Device: "other"})
	// fake transport derives Seq on exchange; test may use direct fixture below if needed.
	run()
	data, _ = os.ReadFile(filepath.Join(folder, "A.md"))
	if ParseFront(string(data)).str("status") != "open" || !containsString(ParseFront(string(data)).strings("contexts"), "work") {
		t.Fatalf("native label change not written: %s", data)
	}
}
func TestBridgeComplexDependencyPreserved(t *testing.T) {
	e := &engine{tn: &notesState{set: DefaultTNSettings()}}
	f := ParseFront("---\nblockedBy:\n  - uid: '[[A]]'\n    reltype: STARTTOSTART\n    gap: P1D\n---\n")
	if _, ok := e.bridgeBlocked(f, "b"); ok {
		t.Fatal("reduced complex dependency")
	}
	if safeBridgeRRULE("FREQ=WEEKLY;WKST=SU", "FREQ=WEEKLY;WKST=SU", "2026-01-01") {
		t.Fatal("lost week start")
	}
}

type bridgeNativeTransport struct{ service *nativesync.Service }

func (n bridgeNativeTransport) Exchange(ctx context.Context, req Request) (Reply, error) {
	ops := make([]nativesync.Op, len(req.Ops))
	for i, op := range req.Ops {
		ops[i] = nativesync.Op{ID: op.ID, Entity: op.Entity, EntityID: op.EntityID, Field: op.Field, Value: op.Value, TS: op.TS, Device: op.Device}
	}
	if len(ops) > 0 {
		if _, err := n.service.ApplyStrict(ctx, "user", ops); err != nil {
			return Reply{}, err
		}
	}
	received, cursor, more, err := n.service.Pull(ctx, "user", req.Cursor, req.Device, 1000)
	if err != nil {
		return Reply{}, err
	}
	rep := Reply{Cursor: cursor, HasMore: more, ServerTime: time.Now().UnixMilli()}
	for _, op := range received {
		rep.Ops = append(rep.Ops, Op{ID: op.ID, Entity: op.Entity, EntityID: op.EntityID, Field: op.Field, Value: op.Value, TS: op.TS, Device: op.Device, Seq: op.Seq})
	}
	return rep, nil
}

func TestBridgeNativeServerProperties(t *testing.T) {
	db, err := storetest.OpenDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := nativesync.NewService(db)
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://test")
	folder := filepath.Join(dir, "Tasks")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(folder, "A.md")
	body := "---\ntitle: A\ntags: [task]\nstatus: in-progress\ncontexts: [Home]\nprojects: ['[[Main Project]]']\nscheduled: 2026-12-25T10:00\nreminders:\n  - id: local-r\n    type: relative\n    relatedTo: scheduled\n    offset: '-PT15M'\n    description: keep this\n---\n[[Harmonies]]\n"
	if err := os.WriteFile(aPath, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "B.md"), []byte("---\ntitle: B\ntags: [task]\nprojects: ['[[0 Tasks/Tasks/A]]']\nblockedBy:\n  - uid: '[[0 Tasks/Tasks/A]]'\n    reltype: FINISHTOSTART\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() *Report {
		t.Helper()
		rep, err := Sync(context.Background(), Options{Dir: dir, State: st, Transport: bridgeNativeTransport{service}, UserID: "user", TaskNotesOnly: true, TaskNotesVaultPath: "0 Tasks/Tasks", ObsidianVaultName: "Test Vault", MaxDeletes: 5, Loc: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		st, err = LoadState(dir)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	if rep := run(); rep.Created != 2 {
		t.Fatalf("%+v", rep)
	}
	var a, b string
	for id, p := range st.TaskNotes.Notes {
		if p == "A.md" {
			a = id
		}
		if p == "B.md" {
			b = id
		}
	}
	if st.Store.Get("task", b).Str("parent_id") != a {
		t.Fatal("parent not created")
	}
	if len(st.Store.IDs("attachment")) != 1 || len(st.Store.IDs("reminder")) != 1 {
		t.Fatalf("missing link/reminder %v %v", st.Store.IDs("attachment"), st.Store.IDs("reminder"))
	}
	rid := st.Store.IDs("reminder")[0]
	if r := st.Store.Get("reminder", rid); r.Num("offset_minutes") != -15 {
		t.Fatalf("%v", r)
	}
	if rep := run(); rep.Written != 0 || rep.Created != 0 || rep.Updated != 0 {
		t.Fatalf("not stable %+v", rep)
	}
	text, err := os.ReadFile(aPath)
	if err != nil {
		t.Fatal(err)
	}
	text = []byte(strings.Replace(string(text), "-PT15M", "-PT45M", 1))
	if err := os.WriteFile(aPath, text, 0600); err != nil {
		t.Fatal(err)
	}
	run()
	if r := st.Store.Get("reminder", rid); r.Num("offset_minutes") != -45 {
		t.Fatalf("reminder edit lost %v", r)
	}
	if len(st.Store.IDs("reminder")) != 1 {
		t.Fatal("duplicate reminder")
	}
	if _, err := service.ApplyStrict(context.Background(), "user", []nativesync.Op{{ID: "native-reminder-change", Entity: "reminder", EntityID: rid, Field: "offset_minutes", Value: jsonOf(-10), TS: time.Now().UnixMilli() + 100, Device: "phone"}}); err != nil {
		t.Fatal(err)
	}
	run()
	text, _ = os.ReadFile(aPath)
	if !strings.Contains(string(text), "-PT10M") || !strings.Contains(string(text), "keep this") {
		t.Fatal(string(text))
	}
}
func TestBridgeMigrationExistingTask(t *testing.T) {
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	folder := filepath.Join(dir, "Tasks")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	p := "A.md"
	raw := "---\ntitle: A\ntags: [task]\nstatus: in-progress\ncontexts: [Home]\nopentodo-id: existing\n---\n"
	if err := os.WriteFile(filepath.Join(folder, p), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fake{log: append(task("existing", "A", "", map[string]any{"labels": []string{"old-label"}}), row("label", "old-label", map[string]any{"name": "home"})...)}
	for _, op := range f.log {
		st.Store.Apply(op)
	}
	st.Cursor = int64(len(f.log))
	st.TaskNotes.Notes["existing"] = p
	st.TaskNotes.Hashes[p] = hashOf([]byte(raw))
	st.Initialized = true
	oldDevice := st.Device
	rep, err := Sync(context.Background(), Options{Dir: dir, State: st, Transport: f, Loc: time.UTC, TaskNotesOnly: true, MaxDeletes: 0})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Created != 0 {
		t.Fatalf("duplicate task %+v", rep)
	}
	st, err = LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Device != oldDevice || st.TaskNotes.Notes["existing"] != p || st.TaskNotes.PropertiesVersion != 1 {
		t.Fatal("migration lost binding")
	}
	labels := st.Store.Get("task", "existing").Strs("labels")
	var names []string
	for _, l := range labels {
		names = append(names, st.Store.Get("label", l).Str("name"))
	}
	if !containsString(names, "status/in-progress") || !containsString(names, "context/home") || containsString(names, "home") {
		t.Fatalf("migration labels %v", names)
	}
}
func TestBridgeRejectsCycle(t *testing.T) {
	dir := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	folder := filepath.Join(dir, "Tasks")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"A", "B"} {
		other := "A"
		if p == "A" {
			other = "B"
		}
		if err := os.WriteFile(filepath.Join(folder, p+".md"), []byte("---\ntitle: "+p+"\ntags: [task]\nprojects: ['[["+other+"]]']\n---\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f := &fake{}
	_, err := Sync(context.Background(), Options{Dir: dir, State: st, Transport: f, Loc: time.UTC, TaskNotesOnly: true, MaxDeletes: 0})
	if err == nil || !strings.Contains(err.Error(), "cycle") || len(f.received) != 0 {
		t.Fatalf("cycle not rejected before push: %v %d", err, len(f.received))
	}
}
