package vault

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// DeletionPolicy enables the bridge's permanent-delete lifecycle. A nil
// policy preserves the older vault/CLI behavior. Disabled limits do not
// disable the inventory, identity and conditional-write safeguards.
type DeletionPolicy struct {
	Enabled              bool
	MaxCount, MaxPercent int
}

func (p DeletionPolicy) Validate() error {
	if p.MaxCount < 0 || p.MaxPercent < 0 || p.MaxPercent > 100 {
		return fmt.Errorf("invalid permanent deletion policy")
	}
	return nil
}

const bridgeToApp = "TaskNotes → OpenTodo"
const bridgeToNotes = "OpenTodo → TaskNotes"

// prepareBridgePurges runs before merge or server writes. A disappearance
// from active storage alone remains a soft-delete; only a previously linked
// archive disappearance or an explicit server purge is irreversible.
func (e *engine) prepareBridgePurges() error {
	policy := e.o.DeletionPolicy
	if policy == nil {
		return nil
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	tn := e.st.TaskNotes
	e.bridgePurges = map[string]string{}
	found := map[string]string{}
	for path, id := range e.tn.taskOf {
		found[id] = path
	}
	for _, id := range sortedKeys(tn.Notes) {
		if _, held := e.o.TaskNotesHolds[id]; held {
			continue
		}
		path := found[id]
		row := e.app.Get("task", id)
		if tn.PendingPurges[id] {
			if row != nil { return fmt.Errorf("purge conflict: previously purged task exists again") }
			if path != "" {
				n := e.tn.notes[path]
				if n == nil || n.skip || hashOf(n.raw) != tn.Hashes[tn.Notes[id]] {
					return fmt.Errorf("purge conflict: linked TaskNote was edited; review before deleting")
				}
			}
			e.bridgePurges[id] = bridgeToNotes
			continue
		}
		if !e.o.TaskNotesArchive || tn.ArchiveOrigins[id] == "" || path != "" {
			continue
		}
		if row == nil || row.Live() {
			return fmt.Errorf("purge conflict: archived note is missing but OpenTodo task is not confirmed in Trash")
		}
		e.bridgePurges[id] = bridgeToApp
	}
	// The native endpoint cascades to trashed descendants. Do not silently
	// purge a descendant whose file was not also intentionally removed.
	for _, id := range e.app.IDs("task") {
		row := e.app.Get("task", id)
		if row.Live() {
			continue
		}
		if e.bridgePurges[row.Str("parent_id")] == bridgeToApp && e.bridgePurges[id] != bridgeToApp {
			return fmt.Errorf("purge conflict: a trashed subtask has not been deleted in TaskNotes")
		}
	}
	n := len(e.bridgePurges)
	if n > 0 && len(e.reseed) > 0 { return fmt.Errorf("purge conflict: server generation changed") }
	if policy.Enabled && (n > policy.MaxCount || n > 0 && n*100 > policy.MaxPercent*len(tn.Notes)) {
		return fmt.Errorf("deletion guard: %d permanent deletions exceed configured maximum %d / %d%%", n, policy.MaxCount, policy.MaxPercent)
	}
	for _, id := range sortedKeys(e.bridgePurges) {
		title := e.bridgeTaskTitle(id)
		if title == "" {
			if n := e.tn.notes[found[id]]; n != nil {
				title = n.f.str(e.tn.set.key("title"))
			}
		}
		if e.bridgePurges[id] == bridgeToNotes && found[id] == "" {
			continue // both sides already absent: no destination write
		}
		e.bridgeChange("deleted", e.bridgePurges[id], title, nil)
		if e.bridgePurges[id] == bridgeToApp {
			e.rep.event("purge-task", "", id, "permanent deletion in OpenTodo: %q", title)
		}
	}
	return nil
}

// Execute only after the stable inventory check and after all ordinary pushes
// were accepted. Re-pull and confirm explicit purge tombstones. An interrupted
// request is recovered from the same old cursor, not by guessing at a 404.
func (e *engine) executeBridgePurges(ctx context.Context) error {
	if e.o.DeletionPolicy == nil { return nil }
	for id := range e.st.TaskNotes.PendingPurges {
		if _, held := e.o.TaskNotesHolds[id]; !held && e.bridgePurges[id] == "" {
			return fmt.Errorf("purge arrived during sync; retrying with a new inventory")
		}
	}
	if len(e.bridgePurges) == 0 { return nil }
	if e.o.Settled != nil && !e.o.Settled() {
		return fmt.Errorf("snapshot changed during permanent deletion preflight")
	}
	outgoing := map[string]bool{}
	for id, direction := range e.bridgePurges {
		if direction == bridgeToApp {
			outgoing[id] = true
		}
	}
	if len(outgoing) == 0 {
		return nil
	}
	transport, ok := e.t.(interface {
		PurgeTask(context.Context, string) error
	})
	if !ok {
		return fmt.Errorf("incompatible OpenTodo transport: task purge not supported")
	}
	// Children first, avoiding implicit cascades where possible.
	for len(outgoing) > 0 {
		parents := map[string]bool{}
		for id := range outgoing {
			parents[e.app.Get("task", id).Str("parent_id")] = true
		}
		progress := false
		for _, id := range sortedKeys(outgoing) {
			if parents[id] {
				continue
			}
			if !e.st.TaskNotes.PendingPurges[id] {
				row := e.app.Get("task", id)
				if row == nil || row.Live() {
					return fmt.Errorf("purge conflict: OpenTodo task is no longer in Trash")
				}
				if e.o.VerifyPurgeAbsence != nil {
					if err := e.o.VerifyPurgeAbsence(id); err != nil { return err }
				}
				if err := transport.PurgeTask(ctx, id); err != nil {
					return err
				}
				if err := e.pull(ctx); err != nil {
					return err
				}
				if !e.st.TaskNotes.PendingPurges[id] {
					return fmt.Errorf("incompatible OpenTodo purge response: missing sync tombstone")
				}
			}
			delete(outgoing, id)
			progress = true
		}
		if !progress {
			return fmt.Errorf("purge conflict: cyclic task ancestry")
		}
	}
	return nil
}

// The private stage is removed only after the guard. The outer DAV journal
// turns this into a conditional delete against the exact inventoried bytes.
func (e *engine) planBridgePurge(id, p string, dry bool) error {
	tn := e.st.TaskNotes
	if e.bridgePurges[id] == bridgeToNotes {
		if n := e.tn.notes[p]; n != nil {
			if !dry {
				full := filepath.Join(e.tn.dir, filepath.FromSlash(p))
				if !unchanged(full, n.raw, true) {
					return fmt.Errorf("purge conflict: linked TaskNote changed during sync")
				}
				if err := os.Remove(full); err != nil {
					return err
				}
			}
			e.rep.Files = append(e.rep.Files, e.notePath(p))
			e.rep.event("deleted", e.notePath(p), id, "permanently deleted linked TaskNote")
		}
	}
	e.unlinkNote(id)
	delete(tn.ArchiveOrigins, id)
	delete(tn.ArchiveBases, id)
	delete(tn.PendingPurges, id)
	return nil
}
