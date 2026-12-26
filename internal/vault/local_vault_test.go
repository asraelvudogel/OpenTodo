//go:build linux

package vault

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localFixture(t *testing.T) (string, DAV) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"TaskNotes/Tasks", "TaskNotes/Archive", ".obsidian/plugins/tasknotes"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, tnSettingsFile), []byte(`{"moveArchivedTasks":true,"archiveFolder":"TaskNotes/Archive"}`), 0600); err != nil {
		t.Fatal(err)
	}
	d, closeRoot, err := OpenLocalDAV(root, "TaskNotes/Tasks", tnSettingsFile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRoot)
	return root, d
}
func TestLocalVaultLifecycle(t *testing.T) {
	ctx := context.Background()
	root, d := localFixture(t)
	s := newServer(t)
	id := s.create("tasks", map[string]any{"title": "Local task"})
	tr := &HTTPTransport{URL: s.url, Token: s.token, BridgeContract: true}
	o := DAVOptions{DAV: d, DataDir: t.TempDir(), Profile: "default", Server: s.url, UserID: s.user, Sync: Options{Transport: tr, Loc: time.UTC, MaxDeletes: 0, ArchivePolicy: &ArchivePolicy{WarnCount: 1, WarnPercent: 20, MaxCount: 10, MaxPercent: 80}}}
	active := filepath.Join(root, "TaskNotes/Tasks/Local task.md")
	archived := filepath.Join(root, "TaskNotes/Archive/Local task.md")
	run := func() {
		t.Helper()
		if _, err := SyncDAV(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	o.Sync.DryRun = true
	run()
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatal("dry run wrote task")
	}
	o.Sync.DryRun = false
	run()
	b, err := os.ReadFile(active)
	if err != nil || ParseFront(string(b)).str(keyID) != id {
		t.Fatal("export failed", err)
	}
	// Import a separate TaskNote, then re-run without duplicates.
	note := filepath.Join(root, "TaskNotes/Tasks/Other.md")
	if err := os.WriteFile(note, []byte("---\ntags: [task]\nstatus: open\ntitle: Other\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run()
	b, err = os.ReadFile(note)
	if err != nil || ParseFront(string(b)).str(keyID) == "" {
		t.Fatal("import failed", err)
	}
	run()
	s.do("DELETE", "/api/v1/tasks/"+id, nil)
	run()
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatal("active task not moved")
	}
	b, err = os.ReadFile(archived)
	if err != nil || !DefaultTNSettings().archived(ParseFront(string(b))) {
		t.Fatal("archive missing", err)
	}
	s.do("PATCH", "/api/v1/tasks/"+id, map[string]any{"deleted_at": nil})
	run()
	run()
	if _, err = os.Stat(active); err != nil {
		t.Fatal("restore failed", err)
	}
	if _, err = os.Stat(archived); !os.IsNotExist(err) {
		t.Fatal("archive still exists")
	}
	// Do not mistake a wrong mount for an empty collection.
	_, other := localFixture(t)
	o.DAV = other
	if _, err := SyncDAV(ctx, o); err == nil || !strings.Contains(err.Error(), "another account or folder") {
		t.Fatalf("binding should reject mount change: %v", err)
	}
}
func TestLocalVaultConditionalWrites(t *testing.T) {
	ctx := context.Background()
	root, d := localFixture(t)
	filename := filepath.Join(root, "TaskNotes/Tasks/name.md")
	if err := os.WriteFile(filename, []byte("original"), 0640); err != nil {
		t.Fatal(err)
	}
	raw, _ := d.resource("name.md")
	before, ok, err := d.get(ctx, raw)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte("external edit"), 0640); err != nil {
		t.Fatal(err)
	}
	after := []byte("bridge edit")
	if err := applyDAVMutation(ctx, d, davMutation{Path: "name.md", Before: &before, After: &after}); err == nil {
		t.Fatal("stale edit accepted")
	}
	current, _, _ := d.get(ctx, raw)
	if err := applyDAVMutation(ctx, d, davMutation{Path: "name.md", Before: &current, After: &after}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filename)
	if info.Mode().Perm() != 0640 {
		t.Fatal("permissions lost")
	}
	if err := applyDAVMutation(ctx, d, davMutation{Path: "name.md", After: &[]byte{1}}); err == nil {
		t.Fatal("existing destination overwritten")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "TaskNotes/Tasks/link")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.snapshot(ctx); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := os.Remove(filepath.Join(root, "TaskNotes/Tasks/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "TaskNotes/Tasks"), filepath.Join(root, "TaskNotes/Disappeared")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.snapshot(ctx); err == nil {
		t.Fatal("missing tasks folder treated as empty")
	}
}
func TestGenericDAVArchiveConfig(t *testing.T) {
	d := DAV{Root: "https://dav.example/vault/TaskNotes/Tasks/", SettingsURL: "https://dav.example/vault/" + tnSettingsFile}
	got, err := d.resolveArchive([]byte(`{"moveArchivedTasks":true,"archiveFolder":"TaskNotes/Archive"}`))
	if err != nil || got != "https://dav.example/vault/TaskNotes/Archive/" {
		t.Fatalf("%s %v", got, err)
	}
	d.ArchiveURL = "https://dav.example/other/Archive/"
	if _, err := d.resolveArchive(nil); err == nil {
		t.Fatal("archive outside configured vault accepted")
	}
}

func TestLocalMoveJournalRecoveryAndCollision(t *testing.T) {
	ctx := context.Background()
	root, d := localFixture(t)
	d.ArchiveURL = d.local.url("TaskNotes/Archive") + "/"
	src := filepath.Join(root, "TaskNotes/Tasks/move.md")
	dst := filepath.Join(root, "TaskNotes/Archive/move.md")
	original := []byte("---\nopentodo-id: original\ntags: [task]\n---\n")
	if err := os.WriteFile(src, original, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := d.resource("move.md")
	before, _, err := d.get(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	after := archiveTag(DefaultTNSettings(), ParseFront(string(original)), true)
	m := davMutation{Path: "move.md", MoveTo: archivePrefix + "move.md", Before: &before, After: &after}
	if err = os.WriteFile(dst, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = applyDAVMove(ctx, d, m); err == nil {
		t.Fatal("destination collision accepted")
	}
	if b, _ := os.ReadFile(dst); string(b) != "unrelated" {
		t.Fatal("destination changed")
	}
	if err = os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	// Simulate process death after the atomic move, before the archive tag update.
	target, _ := d.bridgeResource(m.MoveTo)
	resp, err := d.request(ctx, "MOVE", raw, nil, map[string]string{"If-Match": before.ETag, "Destination": target, "Overwrite": "F"})
	if err != nil || resp.StatusCode != 204 {
		t.Fatalf("move failed: %v %v", resp, err)
	}
	resp.Body.Close()
	if err = applyDAVMove(ctx, d, m); err != nil {
		t.Fatal("journal recovery:", err)
	}
	if err = applyDAVMove(ctx, d, m); err != nil {
		t.Fatal("replay not idempotent:", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != string(after) {
		t.Fatal("archive tag lost")
	}
	if _, err = os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
}
