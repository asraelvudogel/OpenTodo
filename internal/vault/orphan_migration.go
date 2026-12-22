package vault

import "fmt"

// prepareOrphanImport is deliberately limited to a new dedicated state.
// It never reassigns IDs in an existing sync, including IDs of purged tasks.
func (e *engine) prepareOrphanImport() error {
	ns := e.tn
	if !e.o.TaskNotesImportOrphans || !e.o.TaskNotesOnly || ns == nil {
		return nil
	}
	candidates := map[string]string{}
	seen := map[string]string{}
	expected := map[string]bool{}
	duplicate := false
	for _, p := range sortedKeys(ns.notes) {
		n := ns.notes[p]
		id := n.f.str(keyID)
		if id != "" {
			if seen[id] != "" {
				duplicate = true
			}
			seen[id] = p
		}
		if ns.set.archived(n.f) || e.o.TaskNotesArchive && archivePath(p) {
			continue
		}
		newID := e.newID("task", "tasknotes:"+p)
		expected[newID] = true
		if id != "" && e.app.Get("task", id) == nil && e.base.Get("task", id) == nil {
			candidates[p] = newID
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if e.st.Initialized || len(e.st.TaskNotes.Notes) != 0 || e.startCursor != 0 {
		return fmt.Errorf("orphan migration refused: use a fresh dedicated sync state; existing identities are protected")
	}
	if duplicate {
		return fmt.Errorf("orphan migration refused: duplicate opentodo-id in inventory")
	}
	for _, id := range e.app.IDs("task") {
		// IDs from a previously interrupted attempt with the same persisted
		// device and paths are allowed, but never trashed or unrelated tasks.
		if !expected[id] || !e.app.Get("task", id).Live() {
			return fmt.Errorf("orphan migration refused: destination contains unrelated or trashed tasks; use an empty account")
		}
	}
	ns.orphans = candidates
	for _, p := range sortedKeys(candidates) {
		e.rep.event("orphan-migration", e.notePath(p), candidates[p], "replace orphaned opentodo-id %s with %s in %s", ns.notes[p].f.str(keyID), candidates[p], e.notePath(p))
	}
	return nil
}
