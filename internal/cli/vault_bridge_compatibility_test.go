package cli

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestVaultBridgeCompatibilityCheck(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.put("task", "test0001", map[string]any{"title": "unchanged"})
	dir := t.TempDir()
	path := filepath.Join(dir, "pending.json")
	writeFile(t, path, "existing journal")
	// No WebDAV config. A compatibility check must never touch WebDAV or the journal.
	h.requestLog()
	var out struct{ Compatibility, Written, Created, Updated, Trashed int }
	if err := json.Unmarshal([]byte(h.mustRun("--json", "vault", "webdav", "--compatibility-check", "--data-dir", dir)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Compatibility != 1 || out.Written != 0 || out.Created != 0 || out.Updated != 0 || out.Trashed != 0 {
		t.Fatalf("unexpected probe result: %+v", out)
	}
	if syncRequests(h.requestLog()) != 1 || readFile(t, path) != "existing journal" || h.task("test0001")["title"] != "unchanged" {
		t.Fatal("probe touched production task or state")
	}
}
