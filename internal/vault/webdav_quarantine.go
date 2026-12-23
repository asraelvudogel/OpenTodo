package vault

import (
	"fmt"
	"strings"
)

// taskNoteHolds fences known paths and IDs before merging. Existing holds are
// persistent: an absent file cannot silently turn a failed save into a delete.
// Ambiguous moves/IDs still fail closed rather than guessing which file to use.
func taskNoteHolds(tn *TaskNotesState, set *TNSettings, files davSnapshot) (map[string]string, error) {
	holds := map[string]string{}
	fronts := map[string]*Front{}
	byID := map[string][]string{}
	for p, f := range files {
		front := ParseFront(string(f.Data))
		fronts[p] = front
		if id := front.str(keyID); id != "" {
			byID[id] = append(byID[id], p)
		}
	}
	for _, id := range sortedKeys(tn.Notes) {
		p := tn.Notes[id]
		f, present := fronts[p]
		if !present {
			if _, held := tn.Quarantined[id]; held {
				// A move with a valid unique identity can safely be handled
				// by normal matching, including an archive move.
				if ps := byID[id]; len(ps) == 1 && set.isTaskNote(fronts[ps[0]]) && countFrontKey(fronts[ps[0]], keyID) == 1 {
					continue
				}
				holds[id] = "held file missing; restore its valid identity"
			}
			continue
		}
		switch {
		case !f.Has:
			holds[id] = "missing or incomplete YAML frontmatter"
		case !set.isTaskNote(f):
			if set.IdentificationMethod == "property" && set.PropertyName != "" {
				holds[id] = fmt.Sprintf("configured TaskNotes property %q does not match", set.PropertyName)
			} else {
				holds[id] = fmt.Sprintf("configured TaskNotes tag %q does not match", set.TaskTag)
			}
		case countFrontKey(f, keyID) != 1 || strings.TrimSpace(f.str(keyID)) == "":
			holds[id] = "missing or unreadable opentodo-id"
		case f.str(keyID) != id:
			holds[id] = "opentodo-id differs from tracked identity"
		}
		if _, held := holds[id]; held {
			if claimed := f.str(keyID); claimed != "" && claimed != id {
				// A different identity is ambiguous, even if it is not
				// yet tracked; do not allow it to be re-exported elsewhere.
				return nil, fmt.Errorf("tracked TaskNote identity conflict: %q has a different opentodo-id", p)
			}
			for _, other := range byID[id] {
				if other != p {
					return nil, fmt.Errorf("tracked TaskNote identity conflict: %q and another file claim the same ID", p)
				}
			}
		}
	}
	for id := range holds {
		if _, present := fronts[tn.Notes[id]]; present {
			continue
		}
		// With a missing quarantined file, a new unidentified note could
		// be its renamed version. Never import it as a new task by guess.
		for p, f := range fronts {
			if set.isTaskNote(f) && f.str(keyID) == "" {
				return nil, fmt.Errorf("tracked TaskNote identity conflict: missing held file and unidentified note %q", p)
			}
		}
	}
	return holds, nil
}

func countFrontKey(f *Front, name string) int {
	n := 0
	for _, k := range f.Keys {
		if k.Name == name {
			n++
		}
	}
	return n
}
