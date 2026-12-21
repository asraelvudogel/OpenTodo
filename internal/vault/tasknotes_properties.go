package vault

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// These namespaces are interpreted only by the TaskNotes-only bridge.
// Normal tags with a reserved prefix are escaped with tag/.
func reservedTNLabel(s string) bool {
	for _, p := range []string{"status/", "context/", "project/", "tag/"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
func tnTagLabel(s string) string {
	if reservedTNLabel(strings.ToLower(s)) {
		return "tag/" + s
	}
	return s
}
func tnStatusLabel(s *TNSettings, status string) string {
	if status == "" || strings.EqualFold(status, s.openStatus()) || strings.EqualFold(status, s.doneStatus()) {
		return ""
	}
	return "status/" + slug(status)
}
func (e *engine) bridgeLabelNames(f *Front, extra []string) []string {
	s := e.tn.set
	var out []string
	for _, t := range f.strings("tags") {
		t = normTag(t)
		if t == "" || strings.EqualFold(t, s.TaskTag) || strings.EqualFold(t, normTag(s.key("archiveTag"))) {
			continue
		}
		out = append(out, tnTagLabel(t))
	}
	for _, c := range f.strings(s.key("contexts")) {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, "context/"+strings.ToLower(encodeURI(c)))
		}
	}
	if l := tnStatusLabel(s, f.str(s.key("status"))); l != "" {
		out = append(out, l)
	}
	for _, p := range extra {
		out = append(out, "project/"+strings.ToLower(encodeURI(p)))
	}
	return out
}

func (e *engine) bridgeLabels(v *view, r Row) []string {
	var out []string
	for _, id := range r.Strs("labels") {
		if v.s.Get("label", id).Live() {
			out = append(out, slug(v.text("label", id, "name")))
		}
	}
	return out
}

func (e *engine) bridgeLabelEdits(v *view, f *Front, r Row, edit func(string, []string)) {
	s := e.tn.set
	want := map[string]bool{}
	for _, l := range e.bridgeLabels(v, r) {
		want[l] = true
	}
	var tags, contexts []string
	for _, t := range f.strings("tags") {
		sl := strings.ToLower(normTag(t))
		if sl == "" || strings.EqualFold(sl, s.TaskTag) || strings.HasPrefix(sl, strings.ToLower(s.TaskTag)+"/") || strings.EqualFold(sl, normTag(s.key("archiveTag"))) {
			tags = append(tags, t)
			delete(want, tnTagLabel(sl))
			continue
		}
		if want[tnTagLabel(sl)] {
			tags = append(tags, t)
			delete(want, tnTagLabel(sl))
		}
	}
	ck := s.key("contexts")
	for _, c := range f.strings(ck) {
		key := "context/" + strings.ToLower(encodeURI(strings.TrimSpace(c)))
		if want[key] {
			contexts = append(contexts, c)
			delete(want, key)
		}
	}
	for _, l := range sortedKeys(want) {
		switch {
		case strings.HasPrefix(l, "context/"):
			if len(l) > 8 {
				if c, err := url.PathUnescape(l[8:]); err == nil {
					contexts = append(contexts, c)
				}
			}
		case strings.HasPrefix(l, "tag/"):
			if len(l) > 4 {
				tags = append(tags, l[4:])
			}
		case !reservedTNLabel(l):
			tags = append(tags, l)
		}
	}
	if !equalStrings(tags, f.strings("tags")) {
		edit("tags", fmListLines("tags", tags, f.get("tags")))
	}
	if !equalStrings(contexts, f.strings(ck)) {
		if len(contexts) == 0 {
			edit(ck, nil)
		} else {
			edit(ck, fmListLines(ck, contexts, f.get(ck)))
		}
	}
}

// A native completion always wins over a stale incompatible status label.
// Multiple matching custom labels are ambiguous: retain the existing status.
func (e *engine) bridgeStatus(v *view, f *Front, r Row) (string, bool) {
	s := e.tn.set
	done := r.Set("completed_at")
	fallback := s.openStatus()
	if done {
		fallback = s.doneStatus()
	}
	var matches []string
	for _, l := range e.bridgeLabels(v, r) {
		val, ok := strings.CutPrefix(l, "status/")
		if !ok {
			continue
		}
		found := ""
		for _, st := range s.Statuses {
			if slug(st.Value) == val {
				if found != "" {
					return "", false
				}
				found = st.Value
			}
		}
		if found == "" {
			if slug(f.str(s.key("status"))) == val {
				found = f.str(s.key("status"))
			} else {
				return "", false
			}
		}
		if s.completed(found) == done {
			matches = append(matches, found)
		}
	}
	if len(matches) > 1 {
		return "", false
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return fallback, true
}

// Project targets retain their vault path rather than collapsing distinct
// paths to the same basename. The native project name is the target path.
func tnTarget(link string) string {
	s := strings.TrimSpace(link)
	if m := wikiLinkRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	return strings.TrimSuffix(strings.TrimSpace(s), ".md")
}
func (e *engine) resolveNoteRef(link string) (string, bool) {
	target := tnTarget(link)
	if target == "" {
		return "", false
	}
	var exact, base []string
	for p, id := range e.tn.taskOf {
		if id == "" || e.tn.notes[p] != nil && (e.tn.notes[p].skip || e.tn.set.archived(e.tn.notes[p].f)) {
			continue
		}
		name := strings.TrimSuffix(p, ".md")
		if strings.EqualFold(target, name) {
			exact = append(exact, id)
		}
		if strings.EqualFold(path.Base(target), path.Base(name)) {
			base = append(base, id)
		}
	}
	if len(exact) == 1 {
		return exact[0], true
	}
	if len(exact) > 1 {
		return "", false
	}
	// Only the known Vault-relative task directory may qualify a path.
	if strings.Contains(target, "/") {
		var qualified []string
		if prefix := strings.Trim(e.tn.vaultPrefix, "/"); prefix != "" {
			for p, id := range e.tn.taskOf {
				if e.tn.notes[p] != nil && (e.tn.notes[p].skip || e.tn.set.archived(e.tn.notes[p].f)) {
					continue
				}
				if strings.EqualFold(target, prefix+"/"+strings.TrimSuffix(p, ".md")) {
					qualified = append(qualified, id)
				}
			}
		}
		if len(qualified) == 1 {
			return qualified[0], true
		}
		return "", len(qualified) == 0
	}
	if len(base) == 1 {
		return base[0], true
	}
	return "", len(base) == 0
}
func (e *engine) projectRef(v, base *view, target string) (string, bool) {
	if id := e.st.TaskNotes.ProjectAliases[strings.ToLower(target)]; id != "" && v.s.Get("project", id).Live() {
		return id, true
	}
	for _, view := range []*view{base, v} {
		if view == nil {
			continue
		}
		var ids []string
		for _, id := range view.s.IDs("project") {
			if view.s.Get("project", id).Live() && v.s.Get("project", id).Live() && strings.EqualFold(view.text("project", id, "name"), target) {
				ids = append(ids, id)
			}
		}
		if len(ids) > 1 {
			return "", false
		}
		if len(ids) == 1 {
			return ids[0], true
		}
	}
	if strings.TrimSpace(target) == "" || len(target) > 200 || strings.ContainsAny(target, "\r\n") {
		return "", false
	}
	return "new-project:" + target, true
}
func (e *engine) bridgeProjectRead(m *mergeRun, f *Front, id string) (project, parent string, extra []string, ok bool) {
	if !tnScalarList(f, e.tn.set.key("projects")) {
		return "", "", nil, false
	}
	for _, l := range f.strings(e.tn.set.key("projects")) {
		target := tnTarget(l)
		if target == "" {
			return "", "", nil, false
		}
		ref, unique := e.resolveNoteRef(l)
		if !unique || ref == id {
			return "", "", nil, false
		}
		if ref != "" {
			if parent != "" && parent != ref {
				return "", "", nil, false
			}
			parent = ref
			continue
		}
		if project == "" {
			var valid bool
			project, valid = e.projectRef(m.av, m.bv, target)
			if valid && strings.HasPrefix(project, "new-project:") && e.st.TaskNotes.PropertiesVersion < 1 {
				// v0.1.1 matched project wikilinks by basename. Keep that
				// known assignment instead of creating a duplicate project.
				old := m.bv.s.Get("task", id).Str("project_id")
				if old != "" && m.av.s.Get("project", old).Live() && strings.EqualFold(m.bv.text("project", old, "name"), path.Base(target)) {
					if e.st.TaskNotes.ProjectAliases == nil {
						e.st.TaskNotes.ProjectAliases = map[string]string{}
					}
					e.st.TaskNotes.ProjectAliases[strings.ToLower(target)] = old
					project = old
				}
			}
			if !valid {
				return "", "", nil, false
			}
		} else {
			extra = append(extra, target)
		}
	}
	// Children inherit the parent's project when no explicit project exists.
	// Parent/project consistency is checked against the complete pending graph.
	return project, parent, extra, true
}
func (e *engine) ensureBridgeProject(v string) string {
	name, newProject := strings.CutPrefix(v, "new-project:")
	if !newProject {
		return v
	}
	id := e.newID("project", "tasknotes:"+strings.ToLower(name))
	if e.fresh["project:"+id] {
		return id
	}
	b := e.body("project", id)
	b["name"], b["color"], b["position"], b["archived"] = name, defaultColor(name), float64(len(e.app.IDs("project"))+len(e.bodies["project"]))*1000, false
	b["parent_id"], b["created_at"], b["deleted_at"] = nil, e.nowMS(), nil
	e.fresh["project:"+id] = true
	e.rep.event("project", "", "", "created project %q", name)
	return id
}

func (e *engine) bridgeProjectEdits(v *view, f *Front, r Row, edit func(string, []string)) {
	k := e.tn.set.key("projects")
	prior := f.strings(k)
	var want []string
	if p := r.Str("parent_id"); p != "" {
		if name := e.tn.storedNoteLink(p); name != "" {
			want = append(want, name)
		} else {
			return
		}
	}
	if pid := r.Str("project_id"); pid != "" && v.s.Get("project", pid).Live() {
		want = append(want, v.text("project", pid, "name"))
	}
	for _, l := range e.bridgeLabels(v, r) {
		if p, ok := strings.CutPrefix(l, "project/"); ok && p != "" {
			if target, err := url.PathUnescape(p); err == nil {
				want = append(want, target)
			}
		}
	}
	var out []string
	used := map[string]bool{}
	for _, target := range want {
		if used[strings.ToLower(target)] {
			continue
		}
		used[strings.ToLower(target)] = true
		// Keep the original path, alias and spelling if it resolves to the same target.
		link := "[[" + target + "]]"
		for _, p := range prior {
			if strings.EqualFold(tnTarget(p), target) || (r.Str("project_id") != "" && target == v.text("project", r.Str("project_id"), "name") && e.st.TaskNotes.ProjectAliases[strings.ToLower(tnTarget(p))] == r.Str("project_id")) {
				link = p
				break
			}
			if ref, ok := e.resolveNoteRef(p); ok && ref != "" && ref == r.Str("parent_id") && target == e.tn.storedNoteLink(ref) {
				link = p
				break
			}
		}
		out = append(out, link)
	}
	if !equalStrings(out, prior) {
		if len(out) == 0 {
			edit(k, nil)
		} else {
			edit(k, fmListLines(k, out, f.get(k)))
		}
	}
}
func (ns *notesState) storedNoteLink(id string) string {
	for p, i := range ns.taskOf {
		if i == id {
			return strings.Trim(strings.Trim(ns.vaultPrefix, "/")+"/"+strings.TrimSuffix(p, ".md"), "/")
		}
	}
	return ""
}

var wikiBodyRE = regexp.MustCompile(`\[\[([^\]\n|]+)(?:\|([^\]\n]+))?\]\]`)
var uriBodyRE = regexp.MustCompile(`\[([^\]\n]+)\]\((obsidian://open\?[^)\s]+)\)`)

func encodeURI(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
func wikiURI(vault, target string) string {
	return "obsidian://open?vault=" + encodeURI(vault) + "&file=" + encodeURI(target)
}

// Only simple links outside Markdown code are converted; embeds and escaped
// links remain literal. The inverse accepts only a link to this vault.
func convertWikiBody(s, vault string, reverse bool) string {
	if vault == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	fence := ""
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			if fence == "" {
				fence = t[:3]
			} else if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if fence != "" || strings.Contains(line, "`") {
			continue
		}
		re := wikiBodyRE
		if reverse {
			re = uriBodyRE
		}
		var b strings.Builder
		last := 0
		for _, idx := range re.FindAllStringSubmatchIndex(line, -1) {
			a, z := idx[0], idx[1]
			if a > 0 && (line[a-1] == '!' || line[a-1] == '\\') {
				continue
			}
			raw := line[a:z]
			m := re.FindStringSubmatch(raw)
			replacement := raw
			if reverse {
				u, err := url.Parse(m[2])
				if err == nil && u.Host == "open" && u.Path == "" && u.Fragment == "" && u.User == nil {
					q, err := url.ParseQuery(u.RawQuery)
					target := q.Get("file")
					if err == nil && len(q) == 2 && len(q["vault"]) == 1 && len(q["file"]) == 1 && q.Get("vault") == vault && target != "" && !strings.ContainsAny(target, "|]\r\n") {
						replacement = "[[" + target
						if m[1] != target {
							replacement += "|" + m[1]
						}
						replacement += "]]"
					}
				}
			} else if !strings.ContainsAny(m[1], "[\r\n") {
				title := m[2]
				if title == "" {
					title = m[1]
				}
				if !strings.ContainsAny(title, "[]") {
					if uri := wikiURI(vault, m[1]); validBridgeLink(uri) {
						replacement = "[" + title + "](" + uri + ")"
					}
				}
			}
			b.WriteString(line[last:a])
			b.WriteString(replacement)
			last = z
		}
		b.WriteString(line[last:])
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// Validate pending parent and dependency graphs before any new op is sent.
// No partial graph is published on a cycle or a cross-scope reference.
func (e *engine) validateBridgeRelations() error {
	parents := map[string]string{}
	blockers := map[string][]string{}
	projects := map[string]string{}
	for _, id := range e.app.IDs("task") {
		r := e.app.Get("task", id)
		if !r.Live() {
			continue
		}
		parents[id] = r.Str("parent_id")
		blockers[id] = r.Strs("blocked_by")
		projects[id] = r.Str("project_id")
	}
	for id, b := range e.bodies["task"] {
		if _, ok := parents[id]; !ok {
			parents[id] = ""
			projects[id] = ""
		}
		if p, ok := b["parent_id"]; ok {
			parents[id], _ = p.(string)
		}
		if p, ok := b["project_id"]; ok {
			projects[id], _ = p.(string)
		}
		if refs, ok := b["blocked_by"].([]string); ok {
			blockers[id] = refs
		}
	}
	// Resolve inherited project after all tasks are planned, independently of order.
	for id, b := range e.bodies["task"] {
		if parents[id] != "" && projects[id] == "" {
			seen := map[string]bool{id: true}
			p := parents[id]
			for p != "" && !seen[p] {
				seen[p] = true
				if projects[p] != "" {
					projects[id] = projects[p]
					b["project_id"] = projects[p]
					break
				}
				p = parents[p]
			}
		}
	}
	visit := func(graph map[string][]string) error {
		state := map[string]int{}
		var walk func(string) error
		walk = func(id string) error {
			if state[id] == 1 {
				return fmt.Errorf("TaskNotes relationship cycle involving task %s", short(id))
			}
			if state[id] == 2 {
				return nil
			}
			state[id] = 1
			for _, to := range graph[id] {
				if _, ok := parents[to]; !ok {
					continue
				}
				if err := walk(to); err != nil {
					return err
				}
			}
			state[id] = 2
			return nil
		}
		for id := range graph {
			if err := walk(id); err != nil {
				return err
			}
		}
		return nil
	}
	graph := map[string][]string{}
	for id, p := range parents {
		if p != "" {
			graph[id] = []string{p}
			if e.bodies["task"][id] != nil && projects[id] != projects[p] {
				return fmt.Errorf("TaskNotes parent requires the same project (%s)", short(id))
			}
		}
	}
	if err := visit(graph); err != nil {
		return err
	}
	for id, refs := range blockers {
		if e.bodies["task"][id] != nil {
			for _, ref := range refs {
				if e.scopeOf(projects[id]) != e.scopeOf(projects[ref]) {
					return fmt.Errorf("TaskNotes blocker in another sharing (%s)", short(id))
				}
			}
		}
	}
	return visit(blockers)
}

func (e *engine) bridgeBlocked(f *Front, id string) (string, bool) {
	k := f.get(e.tn.set.key("blockedBy"))
	if k == nil || k.Kind == kindNull || k.Kind == kindList && len(k.List) == 0 {
		return "", true
	}
	if k.Kind != kindMaps {
		return "", false
	}
	var refs []string
	for _, mp := range k.Maps {
		if typ := mp.Vals["reltype"]; typ != "" && typ != "FINISHTOSTART" {
			return "", false
		}
		if gap := mp.Vals["gap"]; gap != "" && gap != "PT0S" {
			return "", false
		}
		for _, key := range mp.Keys {
			if key != "uid" && key != "reltype" && key != "gap" {
				return "", false
			}
		}
		ref, ok := e.resolveNoteRef(mp.Vals["uid"])
		if !ok || ref == "" || ref == id {
			return "", false
		}
		if !containsString(refs, ref) {
			refs = append(refs, ref)
		}
	}
	sort.Strings(refs)
	return strings.Join(refs, ","), true
}
func containsString(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}
func (e *engine) bridgeBlockedEdits(f *Front, refs []string, key string, edit func(string, []string)) {
	var out []fmMap
	for _, id := range refs {
		target := e.tn.storedNoteLink(id)
		if target == "" {
			return
		}
		mp := fmMap{Keys: []string{"uid", "reltype"}, Vals: map[string]string{"uid": "[[" + target + "]]", "reltype": "FINISHTOSTART"}}
		if fk := f.get(key); fk != nil {
			for _, old := range fk.Maps {
				if ref, ok := e.resolveNoteRef(old.Vals["uid"]); ok && ref == id {
					mp = old
					break
				}
			}
		}
		out = append(out, mp)
	}
	if len(out) == 0 {
		if f.get(key) != nil {
			edit(key, nil)
		}
	} else {
		edit(key, fmMapsLines(key, out))
	}
}

// Inverse edges are derived, never used to create native blockers. A complex
// or unresolved existing inverse is preserved rather than rewritten.
func (e *engine) bridgeInverseEdits(f *Front, refs []string, edit func(string, []string)) {
	key := e.tn.set.key("blocking")
	fk := f.get(key)
	var cur []string
	if fk != nil {
		for _, mp := range fk.Maps {
			if typ := mp.Vals["reltype"]; typ != "" && typ != "FINISHTOSTART" {
				return
			}
			if gap := mp.Vals["gap"]; gap != "" && gap != "PT0S" {
				return
			}
			for _, k := range mp.Keys {
				if k != "uid" && k != "reltype" && k != "gap" {
					return
				}
			}
			ref, ok := e.resolveNoteRef(mp.Vals["uid"])
			if !ok || ref == "" {
				return
			}
			for p, taskID := range e.tn.taskOf {
				if taskID == ref && e.tn.notes[p] != nil {
					if _, valid := e.bridgeBlocked(e.tn.notes[p].f, ref); !valid {
						return
					}
				}
			}
			cur = append(cur, ref)
		}
	}
	sort.Strings(cur)
	if equalStrings(cur, refs) {
		return
	}
	e.bridgeBlockedEdits(f, refs, key, edit)
}

func tnScalarList(f *Front, key string) bool {
	k := f.get(key)
	return k == nil || k.Kind == kindNull || k.Kind == kindScalar || k.Kind == kindList
}

func safeBridgeRRULE(raw, rr, due string) bool {
	for _, p := range strings.Split(strings.ToUpper(rr), ";") {
		if strings.HasPrefix(p, "WKST=") && p != "WKST=MO" {
			return false
		}
		if strings.HasPrefix(p, "UNTIL=") && len(strings.TrimPrefix(p, "UNTIL=")) != 8 {
			return false
		}
	}
	if strings.HasPrefix(strings.ToUpper(raw), "DTSTART") {
		prefix := dtstartPrefixR.FindString(raw)
		if prefix == "" {
			return false
		}
		// A date-valued anchor is representable only when it agrees with the
		// current planned date. Do not silently drop a timed or zoned anchor.
		date := strings.TrimSuffix(strings.TrimPrefix(prefix, "DTSTART:"), ";")
		if len(date) != 8 || date != strings.ReplaceAll(due, "-", "") {
			return false
		}
	}
	return true
}

var bridgeScheduledRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::00(?:\.0+)?)?)?$`)

func bridgeScheduledExact(s string) bool { return bridgeScheduledRE.MatchString(s) }
