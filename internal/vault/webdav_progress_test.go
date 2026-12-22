package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Full sync: import three notes, let two publish despite one lock; retain
// previous state, survive restart/backoff and accept later edits on completed
// notes without replaying their old writes.
func TestDAVLockedFileDefersOnlyItsMutation(t *testing.T) {
	ctx := context.Background()
	d := &testDAV{files: map[string]davFile{}, locked: map[string]bool{"A.md": true}, mutationAttempts: map[string]int{}}
	for _, p := range []string{"A.md", "B.md", "C.md"} {
		d.files[p] = davFile{`"old"`, []byte("---\ntitle: " + p + "\ntags: [task]\n---\n")}
	}
	hs := httptest.NewServer(d)
	defer hs.Close()
	f := &fake{}
	now := time.Now().Truncate(time.Second)
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC, Now: func() time.Time { return now }}}
	run := func() error { _, err := SyncDAV(ctx, o); return err }
	locked := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "file-locked") {
			t.Fatalf("expected file-locked, got %v", err)
		}
	}
	locked(run())
	if d.writes != 2 || d.mutationAttempts["A.md"] != 1 {
		t.Fatalf("publication blocked unrelated files: %v", d.mutationAttempts)
	}
	state, err := LoadState(o.DataDir)
	if err != nil || state.Initialized {
		t.Fatalf("committed incomplete state: %+v %v", state, err)
	}
	sent := len(f.received)
	raw, err := os.ReadFile(filepath.Join(o.DataDir, "pending.json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadDAVProgress(o.DataDir, raw, 3)
	if err != nil || p.Entries[0].Attempts != 1 || !p.Entries[1].Done || !p.Entries[2].Done || p.Entries[0].RetryAt != now.Unix()+30 {
		t.Fatalf("bad progress %+v %v", p, err)
	}
	// A dry-run during recovery must not write or clear the pending plan.
	o.Sync.DryRun = true
	if err := run(); err == nil || !strings.Contains(err.Error(), "dry run") {
		t.Fatal("dry run recovered journal", err)
	}
	o.Sync.DryRun = false
	now = now.Add(29 * time.Second)
	locked(run())
	if d.mutationAttempts["A.md"] != 1 || len(f.received) != sent {
		t.Fatal("retried prematurely or re-pushed")
	}
	now = now.Add(time.Second)
	locked(run())
	p, err = loadDAVProgress(o.DataDir, raw, 3)
	if err != nil || p.Entries[0].Attempts != 2 || p.Entries[0].RetryAt != now.Unix()+60 {
		t.Fatalf("bad second backoff %+v %v", p, err)
	}
	// Another client saves B while A remains locked. B's completed publication
	// must not be replayed against the now newer validator on restart.
	b := d.files["B.md"]
	b.Data = bytes.Replace(b.Data, []byte("title: B.md"), []byte("title: User edit"), 1)
	if bytes.Equal(b.Data, d.files["B.md"].Data) {
		t.Fatalf("fixture edit failed: %s", b.Data)
	}
	b.ETag = `"external"`
	d.files["B.md"] = b
	d.locked["A.md"] = false
	now = now.Add(60 * time.Second)
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if d.mutationAttempts["A.md"] != 3 || d.mutationAttempts["C.md"] != 1 {
		t.Fatalf("unexpected replay %v", d.mutationAttempts)
	}
	if !strings.Contains(string(d.files["B.md"].Data), "User edit") || len(d.files) != 3 {
		t.Fatal("lost edit or duplicate")
	}
	for _, n := range []string{"pending.json", davProgressFile} {
		if _, err := os.Stat(filepath.Join(o.DataDir, n)); !os.IsNotExist(err) {
			t.Fatalf("journal not cleaned: %s %v", n, err)
		}
	}
}

func makeProgressJournal(t *testing.T, o DAVOptions, ms []davMutation) (davJournal, []byte) {
	t.Helper()
	j := davJournal{Binding: o.binding(), State: []byte("fixture state"), Mutations: ms, ArchiveURL: o.DAV.ArchiveURL}
	raw, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(filepath.Join(o.DataDir, "pending.json"), raw); err != nil {
		t.Fatal(err)
	}
	return j, raw
}

func TestDAVLockedConflictAndDelete(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {`"a"`, []byte("a")}, "B.md": {`"b"`, []byte("b")}}, locked: map[string]bool{"A.md": true}, mutationAttempts: map[string]int{}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	now := time.Now().Truncate(time.Second)
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Sync: Options{Now: func() time.Time { return now }}}
	a, b := d.files["A.md"], d.files["B.md"]
	after := []byte("updated")
	j, raw := makeProgressJournal(t, o, []davMutation{{Path: "A.md", Before: &a}, {Path: "B.md", Before: &b, After: &after}})
	if err := o.publish(context.Background(), j, raw); err == nil || !strings.Contains(err.Error(), "file-locked") {
		t.Fatal(err)
	}
	if string(d.files["B.md"].Data) != "updated" || string(d.files["A.md"].Data) != "a" {
		t.Fatal("incorrect partial publication")
	}
	d.files["A.md"] = davFile{`"external"`, []byte("external edit")}
	d.locked["A.md"] = false
	now = now.Add(time.Minute)
	if err := o.publish(context.Background(), j, raw); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict %v", err)
	}
	if string(d.files["A.md"].Data) != "external edit" || d.mutationAttempts["B.md"] != 1 {
		t.Fatal("deleted concurrent edit or replayed B")
	}
	if _, err := os.Stat(StatePath(o.DataDir)); !os.IsNotExist(err) {
		t.Fatal("state advanced")
	}
	if _, err := os.Stat(filepath.Join(o.DataDir, "deleted", hashOf(a.Data)+".md")); err != nil {
		t.Fatal("missing deletion backup", err)
	}
}

func TestDAVProgressRejectsWrongJournalAndOverlappingPaths(t *testing.T) {
	d := DAV{Root: "https://cloud.example/Tasks/"}
	if err := validateDAVMutationPaths(d, []davMutation{{Path: "A.md"}, {Path: "a.md"}}); err == nil {
		t.Fatal("case alias accepted")
	}
	if err := validateDAVMutationPaths(d, []davMutation{{Path: "A.md"}, {Path: "A.md/B.md"}}); err == nil {
		t.Fatal("ancestor accepted")
	}
	dir := t.TempDir()
	p, err := loadDAVProgress(dir, []byte("old"), 1)
	if err != nil {
		t.Fatal(err)
	}
	p.Entries[0].Done = true
	if err := p.save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDAVProgress(dir, []byte("new"), 1); err == nil {
		t.Fatal("progress from another journal accepted")
	}
}

func TestDAVLockedMoveResumesWithoutDuplicate(t *testing.T) {
	for _, mode := range []string{"move", "destination-put"} {
		t.Run(mode, func(t *testing.T) {
			a := davFile{`"a"`, []byte("original")}
			b := davFile{`"b"`, []byte("b")}
			d := &archiveDAVFixture{active: &testDAV{files: map[string]davFile{"A.md": a, "B.md": b}}, archive: &testDAV{files: map[string]davFile{}, locked: map[string]bool{"A.md": mode == "destination-put"}}, moveLocked: mode == "move"}
			hs := httptest.NewServer(d)
			defer hs.Close()
			now := time.Now().Truncate(time.Second)
			o := DAVOptions{DAV: DAV{Root: hs.URL + archiveTestRoot + "Tasks/", ArchiveURL: hs.URL + archiveTestRoot + "Archive/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Sync: Options{Now: func() time.Time { return now }}}
			after, other := []byte("archived"), []byte("updated")
			j, raw := makeProgressJournal(t, o, []davMutation{{Path: "A.md", MoveTo: archivePrefix + "A.md", Before: &a, After: &after}, {Path: "B.md", Before: &b, After: &other}})
			if err := o.publish(context.Background(), j, raw); err == nil || !strings.Contains(err.Error(), "file-locked") {
				t.Fatal(err)
			}
			if string(d.active.files["B.md"].Data) != "updated" {
				t.Fatal("unrelated B not updated")
			}
			if mode == "destination-put" && (d.moves != 1 || string(d.archive.files["A.md"].Data) != "original") {
				t.Fatal("partial MOVE not preserved")
			}
			d.moveLocked = false
			d.archive.locked["A.md"] = false
			now = now.Add(30 * time.Second)
			if err := o.publish(context.Background(), j, raw); err != nil {
				t.Fatal(err)
			}
			if d.moves != 1 || string(d.archive.files["A.md"].Data) != "archived" || len(d.active.files) != 1 {
				t.Fatalf("bad recovery: %+v", d)
			}
		})
	}
}

func TestDAVLockBackoffCapAndOtherErrorsStop(t *testing.T) {
	d := &testDAV{files: map[string]davFile{}, locked: map[string]bool{"A.md": true}, mutationAttempts: map[string]int{}}
	hs := httptest.NewServer(d)
	defer hs.Close()
	now := time.Now().Truncate(time.Second)
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Sync: Options{Now: func() time.Time { return now }}}
	after := []byte("new")
	j, raw := makeProgressJournal(t, o, []davMutation{{Path: "A.md", After: &after}, {Path: "B.md", After: &after}, {Path: "C.md", After: &after}})
	d.fail = true
	if err := o.publish(context.Background(), j, raw); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("expected hard 503, got %v", err)
	}
	if d.mutationAttempts["C.md"] != 0 {
		t.Fatal("continued after non-lock error")
	}
	d.fail = false
	for _, delay := range []int64{30, 60, 120, 240, 480, 600, 600, 600} {
		if err := o.publish(context.Background(), j, raw); err == nil || !strings.Contains(err.Error(), "file-locked") {
			t.Fatal(err)
		}
		p, err := loadDAVProgress(o.DataDir, raw, 3)
		if err != nil || p.Entries[0].RetryAt != now.Unix()+delay {
			t.Fatalf("backoff %+v expected %d err %v", p, delay, err)
		}
		now = now.Add(time.Duration(delay) * time.Second)
	}
	if d.writes != 2 {
		t.Fatal("replayed completed writes")
	}
}

func TestDAVLockedInventoryNoPartialSync(t *testing.T) {
	d := &testDAV{files: map[string]davFile{"A.md": {`"a"`, []byte("---\ntitle: A\ntags: [task]\n---\n")}}}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/Tasks/A.md" {
			w.WriteHeader(423)
			return
		}
		d.ServeHTTP(w, r)
	}))
	defer hs.Close()
	f := &fake{}
	o := DAVOptions{DAV: DAV{Root: hs.URL + "/Tasks/", Username: "user", Password: "pass", allowHTTP: true}, DataDir: t.TempDir(), Profile: "default", Server: "http://fake", UserID: "u", Sync: Options{Transport: f, Loc: time.UTC}}
	if _, err := SyncDAV(context.Background(), o); err == nil || !strings.Contains(err.Error(), "HTTP 423") {
		t.Fatalf("expected locked read: %v", err)
	}
	if len(f.received) != 0 || d.writes != 0 {
		t.Fatal("partial inventory led to writes")
	}
	if _, err := os.Stat(filepath.Join(o.DataDir, "pending.json")); !os.IsNotExist(err) {
		t.Fatal("created pending plan on partial inventory")
	}
}
