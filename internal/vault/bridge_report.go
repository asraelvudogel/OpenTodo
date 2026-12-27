package vault

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ArchivePolicy is opt-in for the WebDAV bridge. Existing engine consumers
// without a policy retain the original combined MaxDeletes cap.
type ArchivePolicy struct {
	WarnCount, WarnPercent, MaxCount, MaxPercent int
}

func (p ArchivePolicy) Validate() error {
	if p.WarnCount < 0 || p.MaxCount < 0 || p.WarnPercent < 0 || p.WarnPercent > 100 || p.MaxPercent < 0 || p.MaxPercent > 100 {
		return fmt.Errorf("invalid archive policy")
	}
	return nil
}

// BridgeReport contains structured, intentionally content-minimal diagnostics.
// Never persist or forward Report.Planned, raw events, descriptions or IDs.
type BridgeReport struct {
	Active         int            `json:"active"`
	Archived       int            `json:"archived"`
	Removed        int            `json:"removed"`
	ArchiveWarning bool           `json:"archive_warning"`
	Changes        []BridgeChange `json:"changes,omitempty"`
}
type BridgeChange struct {
	Kind      string              `json:"kind"`
	Direction string              `json:"direction"`
	Title     string              `json:"title,omitempty"`
	Fields    []string            `json:"fields,omitempty"`
	Details   []BridgeFieldChange `json:"details,omitempty"`
}

// Values are deliberately limited to recognized scheduling/status metadata.
// Never include arbitrary text fields, descriptions, IDs, labels or URLs.
type BridgeFieldChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

var bridgeDate = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}([T ][0-9:.,+Z-]+)?$`)

func bridgeAppValue(field string, raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "—", true
	}
	switch field {
	case "priority", "estimate_minutes", "completed_at":
		var n int64
		if json.Unmarshal(raw, &n) == nil && n >= 0 {
			if field == "completed_at" {
				return time.UnixMilli(n).UTC().Format(time.RFC3339), true
			}
			return strconv.FormatInt(n, 10), true
		}
	case "deadline":
		var date string
		if json.Unmarshal(raw, &date) == nil && bridgeDate.MatchString(date) {
			return date, true
		}
	case "due":
		var d Due
		if json.Unmarshal(raw, &d) == nil && bridgeDate.MatchString(d.Date) {
			if d.Time == nil {
				return d.Date, true
			}
			if bridgeDate.MatchString(d.Date + "T" + *d.Time) {
				return d.Date + " " + *d.Time, true
			}
		}
	}
	return "", false
}
func bridgeNoteValue(kind, value string) (string, bool) {
	if value == "" {
		return "—", true
	}
	switch kind {
	case "scheduled", "due", "completedDate":
		if bridgeDate.MatchString(value) && len(value) < 64 {
			return value, true
		}
	case "priority", "status", "timeEstimate":
		if len([]rune(value)) <= 60 && strings.IndexFunc(value, func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' || r == '.')
		}) < 0 {
			return value, true
		}
	}
	return "", false
}

func bridgeTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > 300 {
		r = r[:300]
	}
	return string(r)
}
func (e *engine) bridgeChange(kind, direction, title string, fields []string) {
	if e.rep.Bridge == nil {
		return
	}
	sort.Strings(fields)
	e.rep.Bridge.Changes = append(e.rep.Bridge.Changes, BridgeChange{Kind: kind, Direction: direction, Title: bridgeTitle(title), Fields: fields})
}
func (e *engine) bridgeTaskTitle(id string) string {
	v := e.newView(e.app, e.sharedSet())
	if title := v.text("task", id, "title"); title != "" {
		return title
	}
	return e.newView(e.base, e.sharedSet()).text("task", id, "title")
}

// A pre-existing active population is captured before merge mutates the
// note map. Percentage fences are intended for mass actions, not singleton
// vaults. Count zero is a valid hard cap; zero warning disables that metric.
func (e *engine) guardBridgeArchives() error {
	p := e.o.ArchivePolicy
	if err := p.Validate(); err != nil {
		return err
	}
	reversible, hard := map[string]string{}, map[string]string{}
	tn := e.st.TaskNotes
	for _, op := range e.ops {
		if op.Entity != "task" || op.Field != "deleted_at" || string(op.Value) == "null" {
			continue
		}
		if e.o.TaskNotesArchive && tn.ArchiveOrigins[op.EntityID] != "" && e.tn.notes[tn.Notes[op.EntityID]] != nil {
			reversible[op.EntityID] = "TaskNotes → OpenTodo"
		} else {
			hard[op.EntityID] = "TaskNotes → OpenTodo"
		}
	}
	for id, path := range tn.Notes {
		if e.bridgePurges[id] != "" { continue }
		if _, already := reversible[id]; already {
			continue
		}
		if _, already := hard[id]; already {
			continue
		}
		n := e.tn.notes[path]
		if n == nil || n.skip || e.app.Get("task", id).Live() || (!e.base.Get("task", id).Live() && !e.previousActive[id]) || archivePath(path) {
			continue
		}
		if e.o.TaskNotesArchive && e.app.Get("task", id) != nil {
			reversible[id] = "OpenTodo → TaskNotes"
		} else {
			hard[id] = "OpenTodo → TaskNotes"
		}
	}
	// Disappearance is never reclassified as an archive solely because a folder
	// is configured. An entirely empty previously populated inventory is unsafe.
	if len(hard) > e.o.MaxDeletes || (len(e.previousActive) >= 2 && len(hard) >= len(e.previousActive)) {
		return fmt.Errorf("deletion guard: %d unverified or destructive removals; cap %d; review inventory", len(hard), e.o.MaxDeletes)
	}
	n, base := len(reversible), len(e.previousActive)
	if n > p.MaxCount || (base >= 10 && n*100 > p.MaxPercent*base) {
		return fmt.Errorf("deletion guard: archive cap exceeded (%d archives; prior active %d; maximum %d / %d%%)", n, base, p.MaxCount, p.MaxPercent)
	}
	e.rep.Bridge.Archived = n
	e.rep.Bridge.Removed = len(hard)
	e.rep.Bridge.ArchiveWarning = n > 0 && (p.WarnCount > 0 && n >= p.WarnCount || base >= 10 && p.WarnPercent > 0 && n*100 >= p.WarnPercent*base)
	for _, id := range sortedKeys(reversible) {
		e.bridgeChange("archived", reversible[id], e.bridgeTaskTitle(id), nil)
	}
	for _, id := range sortedKeys(hard) {
		e.bridgeChange("removed", hard[id], e.bridgeTaskTitle(id), nil)
	}
	return nil
}

// Record outgoing task changes from the actual planned operations. Field names
// are sufficient to debug the merge without exporting arbitrary field values.
func (e *engine) bridgeOutgoing() {
	if e.rep.Bridge == nil {
		return
	}
	byTask := map[string]map[string]bool{}
	byTaskOps := map[string][]Op{}
	for _, op := range e.ops {
		if op.Entity != "task" {
			var field string
			switch op.Entity {
			case "reminder": field = "reminders"
			case "time_entry": field = "time_entries"
			case "attachment": field = "links"
			default: continue
			}
			task := e.app.Get(op.Entity, op.EntityID).Str("task_id")
			if value, ok := e.bodies[op.Entity][op.EntityID]["task_id"].(string); ok { task = value }
			if task != "" {
				if byTask[task] == nil { byTask[task] = map[string]bool{} }
				byTask[task][field] = true
			}
			continue
		}
		if byTask[op.EntityID] == nil {
			byTask[op.EntityID] = map[string]bool{}
		}
		byTask[op.EntityID][op.Field] = true
		byTaskOps[op.EntityID] = append(byTaskOps[op.EntityID], op)
	}
	for _, id := range sortedKeys(byTask) {
		fields := byTask[id]
		if fields["deleted_at"] && !e.fresh["task:"+id] {
			// Archive/removal already recorded by the guard; restores are distinct.
			for _, op := range byTaskOps[id] {
				if op.Entity == "task" && op.EntityID == id && op.Field == "deleted_at" && string(op.Value) == "null" {
					e.bridgeChange("restored", "TaskNotes → OpenTodo", e.bridgeTaskTitle(id), nil)
					break
				}
			}
			continue
		}
		kind := "updated"
		title := e.bridgeTaskTitle(id)
		if e.fresh["task:"+id] {
			kind = "created"
		}
		if s, ok := e.bodies["task"][id]["title"].(string); ok {
			title = s
		}
		e.bridgeChange(kind, "TaskNotes → OpenTodo", title, sortedKeys(fields))
		if kind == "updated" {
			details := []BridgeFieldChange{}
			for _, op := range byTaskOps[id] {
				switch op.Field {
				case "due", "deadline", "priority", "estimate_minutes", "completed_at":
				default:
					continue
				}
				before, bok := bridgeAppValue(op.Field, e.app.Get("task", id).raw(op.Field))
				after, aok := bridgeAppValue(op.Field, op.Value)
				if bok && aok && before != after {
					details = append(details, BridgeFieldChange{Field: op.Field, Before: before, After: after})
				}
			}
			e.rep.Bridge.Changes[len(e.rep.Bridge.Changes)-1].Details = details
		}
	}
}
