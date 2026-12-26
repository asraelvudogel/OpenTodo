package vault

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// NewTaskNotesState initializes a dedicated TaskNotes-only device.
func NewTaskNotesState(profile, server string) *State {
	st := NewState(profile, server)
	st.TaskNotes = &TaskNotesState{Folder: "Tasks", Notes: map[string]string{}, Hashes: map[string]string{}, Archived: map[string]bool{}}
	return st
}

func (e *engine) newTaskNoteFront(id string, v *view) *Front {
	s := e.tn.set
	text := "---\n"
	if s.IdentificationMethod == "property" && s.PropertyName != "" {
		text += strings.Join(fmScalarLine(s.PropertyName, s.PropertyValue), "\n") + "\n"
	} else {
		text += "tags:\n  - " + fmScalar(s.TaskTag) + "\n"
	}
	text += strings.Join(fmScalarLine(s.key("status"), s.openStatus()), "\n") + "\n"
	text += strings.Join(fmScalarLine(s.key("priority"), s.DefaultPriority), "\n") + "\n"
	text += strings.Join(fmScalarLine(s.key("title"), v.text("task", id, "title")), "\n") + "\n"
	if created := int64(e.app.Get("task", id).Num("created_at")); created > 0 {
		text += strings.Join(fmRawLine(s.key("dateCreated"), time.UnixMilli(created).In(e.o.Loc).Format(time.RFC3339Nano)), "\n") + "\n"
	}
	text += "---\n"
	return ParseFront(text)
}

func (e *engine) seedMissingTaskNotes() {
	ns, tn := e.tn, e.st.TaskNotes
	used := map[string]bool{}
	for p := range ns.notes {
		used[strings.ToLower(p)] = true
	}
	for p := range ns.plain {
		used[strings.ToLower(p)] = true
	}
	for _, p := range tn.Notes {
		used[strings.ToLower(p)] = true
	}
	v := e.newView(e.app, e.sharedSet())
	for _, id := range e.app.IDs("task") {
		r := e.app.Get("task", id)
		if !r.Live() || ns.ids[id] || tn.Notes[id] != "" {
			continue
		}
		// Completed/skipped recurrence records belong in the parent's instances.
		if r.Str("series_id") != "" && (r.Set("completed_at") || r.Bool("skipped")) {
			continue
		}
		if pid := r.Str("project_id"); pid != "" && !v.s.Get("project", pid).Live() {
			continue
		}
		title := v.text("task", id, "title")
		title = strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune("\\/:*?\"<>|", r) {
				return '-'
			}
			return r
		}, title)
		title = strings.Trim(title, " .")
		if title == "" {
			title = "Task"
		}
		runes := []rune(title)
		if len(runes) > 48 {
			title = string(runes[:48])
		}
		hash := sha256.Sum256([]byte(id))
		base := fmt.Sprintf("%s-%x", title, hash[:6])
		p := title + ".md"
		if used[strings.ToLower(p)] {
			p = base + ".md"
		}
		for i := 2; used[strings.ToLower(p)]; i++ {
			p = fmt.Sprintf("%s-%d.md", base, i)
		}
		used[strings.ToLower(p)] = true
		tn.Notes[id], ns.ids[id], ns.restore[id] = filepath.ToSlash(p), true, true
		ns.taskOf[filepath.ToSlash(p)] = id
	}
}

func (e *engine) guardTaskNotesDeletes() error {
	if e.o.ArchivePolicy != nil {
		return e.guardBridgeArchives()
	}
	n := 0
	for _, op := range e.ops {
		if op.Entity == "task" && op.Field == "deleted_at" && string(op.Value) != "null" {
			n++
		}
	}
	for id, p := range e.st.TaskNotes.Notes {
		if note := e.tn.notes[p]; note != nil && !e.app.Get("task", id).Live() && e.base.Get("task", id).Live() {
			n++
		}
	}
	if n > e.o.MaxDeletes {
		return fmt.Errorf("deletion guard: %d tasks exceed cap %d; review changes before raising limit", n, e.o.MaxDeletes)
	}
	return nil
}
