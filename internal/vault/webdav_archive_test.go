package vault

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const archiveTestRoot = "/remote.php/dav/files/user/Vault/"

type archiveDAVFixture struct {
	active, archive *testDAV
	moves           int
	failAfterMove   bool
	moveEnabled     bool
	moveLocked      bool
}

func (d *archiveDAVFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if user, pass, ok := r.BasicAuth(); !ok || user != "user" || pass != "pass" {
		w.WriteHeader(401)
		return
	}
	if r.URL.Path == archiveTestRoot+tnSettingsFile {
		fmt.Fprintf(w, `{"moveArchivedTasks":%t,"archiveFolder":"Archive"}`, d.moveEnabled)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, archiveTestRoot)
	folder, p, _ := strings.Cut(rel, "/")
	var src *testDAV
	switch folder {
	case "Tasks":
		src = d.active
	case "Archive":
		src = d.archive
	default:
		w.WriteHeader(404)
		return
	}
	if r.Method == "MOVE" {
		if d.moveLocked {
			w.WriteHeader(423)
			return
		}
		dst, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		toFolder, toPath, _ := strings.Cut(strings.TrimPrefix(dst.Path, archiveTestRoot), "/")
		target := d.archive
		if toFolder == "Tasks" {
			target = d.active
		}
		f, ok := src.files[p]
		_, occupied := target.files[toPath]
		if !ok || occupied || r.Header.Get("Overwrite") != "F" || r.Header.Get("If-Match") != f.ETag {
			w.WriteHeader(412)
			return
		}
		delete(src.files, p)
		f.ETag = fmt.Sprintf("\"move-%d\"", d.moves)
		target.files[toPath] = f
		d.moves++
		if d.failAfterMove {
			d.failAfterMove = false
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(201)
		return
	}
	copy := r.Clone(r.Context())
	copy.URL.Path = "/Tasks/" + p
	copy.URL.RawPath = ""
	rec := httptest.NewRecorder()
	src.ServeHTTP(rec, copy)
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	if r.Method == "PROPFIND" {
		fmt.Fprint(w, strings.ReplaceAll(rec.Body.String(), "/Tasks/", archiveTestRoot+folder+"/"))
	} else {
		w.Write(rec.Body.Bytes())
	}
}
func TestBridgeArchiveLifecycle(t *testing.T) {
	var s *server
	if address := os.Getenv("BRIDGE_TEST_DISPOSABLE_SERVER"); address != "" {
		if address != "http://127.0.0.1:18082" {
			t.Fatal("only disposable loopback test server allowed")
		}
		s = registerTestServer(t, address, "bridge-ci-disposable-setup")
		health := s.do("GET", "/api/v1/health", nil)
		if want := os.Getenv("BRIDGE_TEST_SERVER_VERSION"); want != "" && strings.TrimPrefix(fmt.Sprint(health["version"]), "v") != want {
			t.Fatalf("unexpected server version: %v", health["version"])
		}
	} else {
		s = newServer(t)
	}
	id := s.create("tasks", map[string]any{"title": "Test"})
	transport := &HTTPTransport{URL: s.url, Token: s.token, BridgeContract: true}
	if err := transport.ProbeBridge(context.Background()); err != nil {
		t.Fatalf("compatibility probe: %v", err)
	}

	d := &archiveDAVFixture{active: &testDAV{files: map[string]davFile{}}, archive: &testDAV{files: map[string]davFile{"old.md": {ETag: `"old"`, Data: []byte("---\ntags: [task, archived]\ncustom: keep\n---\n")}}}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	o := DAVOptions{DAV: DAV{Root: hs.URL + archiveTestRoot + "Tasks/", SettingsURL: hs.URL + archiveTestRoot + tnSettingsFile, Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: s.url, UserID: s.user, Sync: Options{Transport: transport, Loc: time.UTC, MaxDeletes: 1}}
	run := func() {
		t.Helper()
		if _, err := SyncDAV(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	}
	run()
	beforeMigration, err := LoadState(o.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	d.moveEnabled = true
	run()
	afterMigration, err := LoadState(o.DataDir)
	if err != nil || beforeMigration.Device != afterMigration.Device {
		t.Fatal("migration changed device", err)
	}
	f := d.active.files["Test.md"]
	if ParseFront(string(f.Data)).str(keyID) != id {
		t.Fatal("missing linked task")
	}
	d.archive.files["duplicate.md"] = f
	if _, err := SyncDAV(context.Background(), o); err == nil {
		t.Fatal("duplicate ID in archive accepted")
	}
	delete(d.archive.files, "duplicate.md")
	s.do("DELETE", "/api/v1/tasks/"+id, nil)
	o.Sync.MaxDeletes = 0
	if _, err := SyncDAV(context.Background(), o); err == nil {
		t.Fatal("deletion guard failed")
	}
	// Strict deletion cap remains 0; a real linked MOVE now uses the
	// independent archive cap instead.
	o.Sync.ArchivePolicy = &ArchivePolicy{WarnCount: 1, WarnPercent: 20, MaxCount: 10, MaxPercent: 80}
	d.failAfterMove = true
	if _, err := SyncDAV(context.Background(), o); err == nil {
		t.Fatal("expected interrupted MOVE")
	}
	recovered, err := SyncDAV(context.Background(), o)
	if err != nil || recovered.Bridge == nil || recovered.Bridge.Archived != 1 || !recovered.Bridge.ArchiveWarning || len(recovered.Bridge.Changes) == 0 || recovered.Bridge.Changes[0].Title != "Test" {
		t.Fatalf("recovered archive report missing: %+v %v", recovered, err)
	}
	if d.moves != 1 || !DefaultTNSettings().archived(ParseFront(string(d.archive.files["Test.md"].Data))) {
		t.Fatalf("archive MOVE/tag/recovery failed: %+v", d.archive.files)
	}
	s.do("PATCH", "/api/v1/tasks/"+id, map[string]any{"deleted_at": nil})
	s.do("PATCH", "/api/v1/tasks/"+id, map[string]any{"title": "Updated on restore"})
	run()
	if d.moves != 2 || DefaultTNSettings().archived(ParseFront(string(d.active.files["Test.md"].Data))) {
		t.Fatal("restore failed")
	}
	run()
	if ParseFront(string(d.active.files["Test.md"].Data)).str("title") != "Updated on restore" {
		t.Fatal("restore lost OpenTodo edit")
	}
	// Simulate TaskNotes moving the file and adding the archive tag itself.
	f = d.active.files["Test.md"]
	delete(d.active.files, "Test.md")
	f.Data = archiveTag(DefaultTNSettings(), ParseFront(string(f.Data)), true)
	f.ETag = `"manual"`
	d.archive.files["Test.md"] = f
	run()
	st, err := LoadState(o.DataDir)
	if err != nil || st.Store.Get("task", id).Live() {
		t.Fatal("TaskNotes archive did not trash native task", err)
	}
	f = d.archive.files["Test.md"]
	delete(d.archive.files, "Test.md")
	f.Data = archiveTag(DefaultTNSettings(), ParseFront(string(f.Data)), false)
	f.ETag = `"manual-restore"`
	d.active.files["Test.md"] = f
	run()
	st, err = LoadState(o.DataDir)
	if err != nil || !st.Store.Get("task", id).Live() {
		t.Fatal("TaskNotes restore did not restore native task", err)
	}
	if string(d.archive.files["old.md"].Data) != "---\ntags: [task, archived]\ncustom: keep\n---\n" {
		t.Fatal("unlinked archive changed")
	}
	// Collision must not overwrite arbitrary archived file.
	d.archive.files["Test.md"] = davFile{ETag: `"foreign"`, Data: []byte("unrelated")}
	s.do("DELETE", "/api/v1/tasks/"+id, nil)
	if _, err := SyncDAV(context.Background(), o); err == nil {
		t.Fatal("occupied destination accepted")
	}
	if string(d.archive.files["Test.md"].Data) != "unrelated" {
		t.Fatal("destination overwritten")
	}
	// Once the collision is removed, complete the move and purge through the
	// native API. The archive is permanent retention, not another trash timer.
	delete(d.archive.files, "Test.md")
	run()
	preserved := d.archive.files["Test.md"].Data
	s.do("DELETE", "/api/v1/tasks/"+id+"/purge", nil)
	run()
	run()
	if string(d.archive.files["Test.md"].Data) != string(preserved) {
		t.Fatal("purge removed or altered archived file")
	}
	if _, ok := d.active.files["Test.md"]; ok {
		t.Fatal("purge resurrected active task")
	}

	// 0.3.0: explicit purge lifecycle, with the old cap still at zero.
	o.Sync.DeletionPolicy = &DeletionPolicy{MaxCount: 50, MaxPercent: 50}
	first := s.create("tasks", map[string]any{"title": "Permanent native"})
	second := s.create("tasks", map[string]any{"title": "Permanent note"})
	report, err := SyncDAV(context.Background(), o)
	if err != nil { t.Fatal(err) }
	count := func(r *Report, direction, kind string) int {
		n := 0
		for _, change := range r.Bridge.Changes {
			if change.Direction == direction && change.Kind == kind { n++ }
		}
		return n
	}
	if count(report, bridgeToNotes, "created") != 2 || count(report, bridgeToApp, "created") != 0 {
		t.Fatalf("incorrect incoming creation report: %+v", report.Bridge)
	}
	s.do("DELETE", "/api/v1/tasks/"+first, nil)
	s.do("DELETE", "/api/v1/tasks/"+second, nil)
	run()
	s.do("DELETE", "/api/v1/tasks/"+first+"/purge", nil)
	delete(d.archive.files, "Permanent note.md")
	o.Sync.DeletionPolicy.Enabled = true
	o.Sync.DeletionPolicy.MaxCount = 0
	if _, err := SyncDAV(context.Background(), o); err == nil {
		t.Fatal("permanent deletion guard did not block")
	}
	if _, ok := d.archive.files["Permanent native.md"]; !ok {
		t.Fatal("guard removed archive")
	}
	o.Sync.DeletionPolicy.Enabled = false
	o.Sync.DryRun = true
	preview, err := SyncDAV(context.Background(), o)
	if err != nil || count(preview, bridgeToNotes, "deleted") != 1 || count(preview, bridgeToApp, "deleted") != 1 {
		t.Fatalf("incorrect purge preview: %+v %v", preview, err)
	}
	if _, ok := d.archive.files["Permanent native.md"]; !ok {
		t.Fatal("dry run removed archive")
	}
	o.Sync.DryRun = false
	report, err = SyncDAV(context.Background(), o)
	if err != nil || count(report, bridgeToNotes, "deleted") != 1 || count(report, bridgeToApp, "deleted") != 1 {
		t.Fatalf("incorrect purge report: %+v %v", report, err)
	}
	if _, ok := d.archive.files["Permanent native.md"]; ok {
		t.Fatal("server purge did not remove archive")
	}
	st, err = LoadState(o.DataDir)
	if err != nil || st.Store.Get("task", first) != nil || st.Store.Get("task", second) != nil || st.TaskNotes.Notes[first] != "" || st.TaskNotes.Notes[second] != "" {
		t.Fatal("permanent purge did not clear linked state", err)
	}
	report, err = SyncDAV(context.Background(), o)
	if err != nil || count(report, bridgeToNotes, "deleted") != 0 || count(report, bridgeToApp, "deleted") != 0 {
		t.Fatalf("purge was replayed: %+v %v", report, err)
	}

}
func TestArchiveConfig(t *testing.T) {
	d := DAV{Root: "https://cloud.example" + archiveTestRoot + "Tasks/", SettingsURL: "https://cloud.example" + archiveTestRoot + tnSettingsFile}
	for _, tc := range []struct{ cfg, want string }{
		{`{"moveArchivedTasks":false}`, ""},
		{`{"moveArchivedTasks":true,"archiveFolder":"0 Tasks/Archive"}`, "https://cloud.example" + archiveTestRoot + "0%20Tasks/Archive/"},
	} {
		got, err := d.resolveArchive([]byte(tc.cfg))
		if err != nil || got != tc.want {
			t.Fatalf("got %q %v", got, err)
		}
	}
	d.ArchiveURL = "https://other.example" + archiveTestRoot + "Archive/"
	if _, err := d.resolveArchive(nil); err == nil {
		t.Fatal("foreign archive accepted")
	}
}

func TestArchiveMoveRequiresValidator(t *testing.T) {
	b := []byte("---\nopentodo-id: task-id\n---\n")
	for _, tag := range []string{"", `W/"weak"`} {
		_, err := pairArchiveMoves([]davMutation{{Path: "task.md", Before: &davFile{ETag: tag, Data: b}}, {Path: archivePrefix + "task.md", After: &b}})
		if err == nil {
			t.Fatal("weak or missing ETag accepted")
		}
	}
	_, err := pairArchiveMoves([]davMutation{{Path: archivePrefix + "task.md", Before: &davFile{ETag: `"tag"`, Data: b}}})
	if err == nil {
		t.Fatal("archive delete accepted")
	}
}
