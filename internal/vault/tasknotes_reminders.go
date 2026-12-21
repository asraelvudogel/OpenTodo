package vault

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OpenTodoApp/opentodo/internal/ids"
)

type bridgeReminder struct {
	source string
	kind   string
	value  int64 // offset minutes or absolute instant
	raw    fmMap
}

func (r bridgeReminder) sig() string { return r.kind + ":" + strconv.FormatInt(r.value, 10) }

var tnOffset = regexp.MustCompile(`^([+-])?P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?)?$`)

func parseTNOffset(s string) (int64, bool) {
	m := tnOffset.FindStringSubmatch(s)
	if m == nil || m[2] == "" && m[3] == "" && m[4] == "" {
		return 0, false
	}
	var n int64
	for i, mult := range []int64{1440, 60, 1} {
		if m[i+2] == "" {
			continue
		}
		v, err := strconv.ParseInt(m[i+2], 10, 32)
		if err != nil {
			return 0, false
		}
		n += v * mult
	}
	if m[1] == "-" {
		n = -n
	}
	return n, n >= -525600 && n <= 525600
}
func renderTNOffset(n int64) string {
	if n < 0 {
		return fmt.Sprintf("-PT%dM", -n)
	}
	return fmt.Sprintf("PT%dM", n)
}
func (e *engine) bridgeReminders(f *Front) ([]bridgeReminder, bool) {
	k := f.get(e.tn.set.key("reminders"))
	if k == nil || k.Kind == kindNull || k.Kind == kindList && len(k.List) == 0 {
		return nil, true
	}
	if k.Kind != kindMaps {
		return nil, false
	}
	var out []bridgeReminder
	seen := map[string]bool{}
	for _, mp := range k.Maps {
		id := mp.Vals["id"]
		if id == "" || seen[id] {
			return nil, false
		}
		seen[id] = true
		r := bridgeReminder{source: id, kind: mp.Vals["type"], raw: mp}
		// Unknown semantics or deadline-relative reminders have no exact native equivalent.
		for _, key := range mp.Keys {
			switch key {
			case "id", "type", "relatedTo", "offset", "absoluteTime", "description":
			default:
				return nil, false
			}
		}
		switch r.kind {
		case "relative":
			if mp.Vals["relatedTo"] != "scheduled" || mp.Vals["absoluteTime"] != "" {
				return nil, false
			}
			var ok bool
			r.value, ok = parseTNOffset(mp.Vals["offset"])
			if !ok {
				return nil, false
			}
		case "absolute":
			if mp.Vals["offset"] != "" || mp.Vals["relatedTo"] != "" {
				return nil, false
			}
			t, err := time.Parse(time.RFC3339Nano, mp.Vals["absoluteTime"])
			if err != nil {
				t, err = time.ParseInLocation("2006-01-02T15:04:05", mp.Vals["absoluteTime"], e.o.Loc)
			}
			if err != nil || t.UnixMilli() <= 0 {
				return nil, false
			}
			r.value = t.UnixMilli()
		default:
			return nil, false
		}
		out = append(out, r)
	}
	return out, true
}

func reminderProjection(r Row) (bridgeReminder, bool) {
	if !r.Live() || r.Bool("urgent") || r.Set("repeat_minutes") || r.Set("radius_m") {
		return bridgeReminder{}, false
	}
	out := bridgeReminder{kind: r.Str("kind")}
	switch out.kind {
	case "relative":
		if !r.Set("offset_minutes") {
			return out, false
		}
		out.value = int64(r.Num("offset_minutes"))
	case "absolute":
		if !r.Set("fire_at") {
			return out, false
		}
		out.value = int64(r.Num("fire_at"))
	default:
		return out, false
	}
	return out, true
}
func bridgeReminderID(task, source string) string {
	if id, ok := strings.CutPrefix(source, "ot-"); ok && id != "" {
		return id
	}
	return ids.NameID("tasknotes-reminder", task+"\x00"+source)
}

// Match an existing native reminder by its exported id, then by a unique
// equivalent reminder. This also avoids duplicates on a 0.1.1 migration.
func (e *engine) matchBridgeReminder(s Store, task string, r bridgeReminder, used map[string]bool) string {
	key := task + "\x00" + r.source
	if id := e.st.TaskNotes.ReminderIDs[key]; id != "" && !used[id] && s.Get("reminder", id).Str("task_id") == task {
		return id
	}
	id := bridgeReminderID(task, r.source)
	if row := s.Get("reminder", id); row != nil && row.Str("task_id") == task && !used[id] {
		return id
	}
	var matches []string
	for _, i := range s.IDs("reminder") {
		row := s.Get("reminder", i)
		if used[i] || row.Str("task_id") != task {
			continue
		}
		if rr, ok := reminderProjection(row); ok && rr.sig() == r.sig() {
			matches = append(matches, i)
		}
	}
	if len(matches) == 1 {
		if e.st.TaskNotes.ReminderIDs == nil {
			e.st.TaskNotes.ReminderIDs = map[string]string{}
		}
		e.st.TaskNotes.ReminderIDs[key] = matches[0]
		return matches[0]
	}
	return ""
}
func (e *engine) mergeBridgeReminders(n *noteFile, task string) {
	list, ok := e.bridgeReminders(n.f)
	if !ok {
		e.rep.warn("%s: unsupported reminders; preserved", e.notePath(n.path))
		return
	}
	used := map[string]bool{}
	for _, r := range list {
		id := e.matchBridgeReminder(e.app, task, r, used)
		if id == "" {
			id = e.matchBridgeReminder(e.base, task, r, used)
		}
		if id == "" {
			matches := 0
			for _, candidate := range e.app.IDs("reminder") {
				row := e.app.Get("reminder", candidate)
				if row.Str("task_id") == task && !used[candidate] {
					if p, ok := reminderProjection(row); ok && p.sig() == r.sig() {
						matches++
					}
				}
			}
			if matches > 1 {
				e.rep.warn("%s: ambiguous duplicate reminders; preserved", e.notePath(n.path))
				return
			}
			id = bridgeReminderID(task, r.source)
			if row := e.app.Get("reminder", id); row != nil {
				e.rep.warn("%s: reminder id collision; preserved", e.notePath(n.path))
				continue
			}
		}
		used[id] = true
		a, b := e.app.Get("reminder", id), e.base.Get("reminder", id)
		ap, aok := reminderProjection(a)
		bp, bok := reminderProjection(b)
		if a != nil && !aok {
			continue
		}
		if aok && ap.sig() == r.sig() {
			continue
		}
		if b != nil && (!bok || a == nil || ap.sig() != bp.sig()) {
			if bok && r.sig() != bp.sig() {
				e.noteConflict(n, []string{"reminders"}, nil)
			}
			continue
		}
		if aok && b == nil {
			continue
		} // a native reminder discovered on upgrade wins
		body := e.body("reminder", id)
		if a == nil {
			body["task_id"], body["created_at"], body["deleted_at"] = task, e.nowMS(), nil
			e.fresh["reminder:"+id] = true
		}
		body["kind"], body["offset_minutes"], body["fire_at"] = r.kind, nil, nil
		if r.kind == "relative" {
			body["offset_minutes"] = r.value
		} else {
			body["fire_at"] = r.value
		}
		body["delivered_at"], body["dismissed_at"] = nil, nil
	}
	// No deletion during migration; old state lacked the reminder inventory.
	if e.st.TaskNotes.PropertiesVersion < 1 {
		return
	}
	for _, id := range e.base.IDs("reminder") {
		b, a := e.base.Get("reminder", id), e.app.Get("reminder", id)
		if used[id] || b.Str("task_id") != task || !rowEqual(a, b) {
			continue
		}
		if _, ok := reminderProjection(a); ok {
			e.body("reminder", id)["deleted_at"] = e.nowMS()
		}
	}
}
func (e *engine) bridgeReminderEdits(v *view, f *Front, task string, edit func(string, []string)) {
	list, ok := e.bridgeReminders(f)
	if !ok {
		return
	}
	old := map[string]bridgeReminder{}
	used := map[string]bool{}
	for _, r := range list {
		if id := e.matchBridgeReminder(v.s, task, r, used); id != "" {
			if row := v.s.Get("reminder", id); row.Live() {
				if _, valid := reminderProjection(row); !valid {
					return
				}
			}
			old[id] = r
			used[id] = true
		} else {
			return
		}
	}
	var out []fmMap
	for _, id := range v.s.IDs("reminder") {
		row := v.s.Get("reminder", id)
		if row.Str("task_id") != task {
			continue
		}
		r, ok := reminderProjection(row)
		if !ok {
			continue
		}
		if prev, ok := old[id]; ok && prev.sig() == r.sig() {
			out = append(out, prev.raw)
			continue
		}
		source := "ot-" + id
		desc := ""
		if prev, ok := old[id]; ok {
			source = prev.source
			desc = prev.raw.Vals["description"]
		}
		mp := fmMap{Keys: []string{"id", "type"}, Vals: map[string]string{"id": source, "type": r.kind}}
		if r.kind == "relative" {
			mp.Keys = append(mp.Keys, "relatedTo", "offset")
			mp.Vals["relatedTo"], mp.Vals["offset"] = "scheduled", renderTNOffset(r.value)
		} else {
			mp.Keys = append(mp.Keys, "absoluteTime")
			mp.Vals["absoluteTime"] = time.UnixMilli(r.value).UTC().Format(time.RFC3339Nano)
		}
		if desc != "" {
			mp.Keys = append(mp.Keys, "description")
			mp.Vals["description"] = desc
		}
		out = append(out, mp)
	}
	// Compare values rather than formatting; keep untouched YAML lines.
	same := len(out) == len(list)
	if same {
		for i, mp := range out {
			if !equalStrings(mp.Keys, list[i].raw.Keys) {
				same = false
				break
			}
			for _, k := range mp.Keys {
				if mp.Vals[k] != list[i].raw.Vals[k] {
					same = false
					break
				}
			}
		}
	}
	if same {
		return
	}
	key := e.tn.set.key("reminders")
	if len(out) == 0 {
		edit(key, nil)
	} else {
		edit(key, fmMapsLines(key, out))
	}
}
