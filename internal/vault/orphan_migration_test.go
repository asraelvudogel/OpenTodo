package vault

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOrphanMigration(t *testing.T) {
	for _, mode := range []string{"default", "migrate", "nonempty", "duplicate", "initialized", "retry", "weak", "archive", "trashed"} {
		t.Run(mode, func(t *testing.T) {
			original := []byte("---\ntitle: Existing\ntags: [task]\nopentodo-id: old-id\ncustom: preserve # comment\n---\nBody\n")
			d := &testDAV{files: map[string]davFile{"A.md": {`"old"`, original}}}
			hs := httptest.NewServer(d)
			defer hs.Close()
			f := &fake{}
			o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, TaskNotesImportOrphans: mode != "default", DryRun: true}}
			if mode == "nonempty" {
				f.log = task("unrelated", "Unrelated", "", nil)
			}
			if mode == "trashed" {
				f.log = task("unrelated", "Trashed", "", map[string]any{"deleted_at": int64(123)})
			}
			if mode == "weak" {
				d.files["A.md"] = davFile{`W/"weak"`, original}
			}
			if mode == "archive" {
				d.files["A.md"] = davFile{`"old"`, []byte(strings.Replace(string(original), "[task]", "[task, archived]", 1))}
			}

			if mode == "duplicate" {
				d.files["B.md"] = d.files["A.md"]
			}
			if mode == "initialized" {
				st := NewTaskNotesState("default", "http://fake")
				st.Initialized = true
				if err := st.Save(o.DataDir); err != nil {
					t.Fatal(err)
				}
			}
			rep, err := SyncDAV(context.Background(), o)
			if mode == "nonempty" || mode == "duplicate" || mode == "initialized" || mode == "weak" || mode == "trashed" {
				if err == nil || !strings.Contains(err.Error(), "orphan migration refused") || len(f.received) != 0 || d.writes != 0 {
					t.Fatalf("expected refusal: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(f.received) != 0 || d.writes != 0 {
				t.Fatal("dry run wrote")
			}
			if _, err := os.Stat(StatePath(o.DataDir)); !os.IsNotExist(err) {
				t.Fatal("dry run persisted state")
			}
			if mode == "default" || mode == "archive" {
				if rep.Created != 0 || len(rep.Warnings) == 0 {
					t.Fatalf("default: %+v", rep)
				}
				return
			}
			if rep.Created != 1 || !strings.Contains(rep.Events[0].Text, "old-id") {
				t.Fatalf("migration plan: %+v", rep)
			}
			o.Sync.DryRun = false
			if mode == "retry" {
				d.fail = true
				if _, err := SyncDAV(context.Background(), o); err == nil {
					t.Fatal("expected journal failure")
				}
				d.fail = false
			}
			if _, err := SyncDAV(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			b := d.files["A.md"].Data
			id := ParseFront(string(b)).str(keyID)
			if id == "" || id == "old-id" || !strings.Contains(string(b), "custom: preserve # comment") || len(d.files) != 1 {
				t.Fatalf("identity or preservation: %s", b)
			}
			sent := len(f.received)
			if _, err := SyncDAV(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if len(f.received) != sent || len(d.files) != 1 {
				t.Fatal("duplicate migration")
			}
		})
	}
}

func TestOrphanMigrationResumeAfterServerPush(t *testing.T) {
	original := []byte("---\ntitle: Existing\ntags: [task]\nopentodo-id: old-id\n---\n")
	d := &testDAV{files: map[string]davFile{"A.md": {`"old"`, original}}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	data := t.TempDir()
	st := NewTaskNotesState("default", "http://fake")
	if err := st.Save(data); err != nil {
		t.Fatal(err)
	}
	e := &engine{st: st}
	id := e.newID("task", "tasknotes:A.md")
	f := &fake{log: task(id, "Existing", "", nil)}
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: data, Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, TaskNotesImportOrphans: true}}
	rep, err := SyncDAV(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Created != 0 || len(d.files) != 1 || ParseFront(string(d.files["A.md"].Data)).str(keyID) != id {
		t.Fatalf("resume: %+v files=%v", rep, d.files)
	}
	for _, op := range f.received {
		if op.Entity == "task" && op.EntityID != id {
			t.Fatal("duplicate task")
		}
	}
}
