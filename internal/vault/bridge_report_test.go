package vault

import (
	"fmt"
	"testing"
)

func TestBridgeArchivePolicy(t *testing.T) {
	makeEngine := func(count int, archived bool) *engine {
		st := NewTaskNotesState("", "")
		e := &engine{o: Options{TaskNotesOnly: true, TaskNotesArchive: true, MaxDeletes: 0, ArchivePolicy: &ArchivePolicy{WarnCount: 10, WarnPercent: 20, MaxCount: 100, MaxPercent: 80}}, st: st, tn: &notesState{notes: map[string]*noteFile{}}, base: Store{}, app: Store{}, rep: &Report{Bridge: &BridgeReport{}}, previousActive: map[string]bool{}}
		e.st.TaskNotes.ArchiveOrigins = map[string]string{}
		for i := 0; i < 190; i++ {
			e.previousActive[fmt.Sprint(i)] = true
		}
		for i := 0; i < count; i++ {
			id := fmt.Sprint(i)
			p := id + ".md"
			e.ops = append(e.ops, Op{Entity: "task", EntityID: id, Field: "deleted_at", Value: []byte("123")})
			if archived {
				e.st.TaskNotes.Notes[id] = p
				e.st.TaskNotes.ArchiveOrigins[id] = p
				e.tn.notes[p] = &noteFile{}
			}
		}
		return e
	}
	for _, tc := range []struct {
		n                    int
		archived, pass, warn bool
	}{{1, true, true, false}, {10, true, true, true}, {100, true, true, true}, {101, true, false, false}, {1, false, false, false}} {
		e := makeEngine(tc.n, tc.archived)
		err := e.guardBridgeArchives()
		if (err == nil) != tc.pass {
			t.Fatalf("%+v: %v", tc, err)
		}
		if tc.pass && (e.rep.Bridge.Archived != tc.n || e.rep.Bridge.ArchiveWarning != tc.warn) {
			t.Fatalf("bad report %+v", e.rep.Bridge)
		}
	}
	e := makeEngine(90, true)
	e.previousActive = map[string]bool{}
	for i := 0; i < 100; i++ {
		e.previousActive[fmt.Sprint(i)] = true
	}
	if e.guardBridgeArchives() == nil {
		t.Fatal("percentage cap bypassed")
	}
}
