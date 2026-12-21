package vault

import (
	"net/url"
	"path"
	"strings"

	"github.com/OpenTodoApp/opentodo/internal/ids"
	"github.com/OpenTodoApp/opentodo/internal/origin"
)

const bridgeLinksKey = "opentodo-links"

func validBridgeLink(raw string) bool {
	if _, ok := origin.ParseObsidianURL(raw); ok {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}
func bridgeAttachmentID(task, raw string) string {
	return ids.NameID("tasknotes-link", task+"\x00"+raw)
}
func bridgeLinkName(raw string) string {
	name := raw
	if l, ok := origin.ParseObsidianURL(raw); ok {
		name = path.Base(l.File)
	} else if u, err := url.Parse(raw); err == nil {
		name = u.Host
	}
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 32 {
			return '-'
		}
		return r
	}, name)
	if name == "" {
		name = "Link"
	}
	rr := []rune(name)
	if len(rr) > 255 {
		name = string(rr[:255])
	}
	return name
}

// Derive native link attachments from body Wikilinks and explicit URL list.
// Binary attachments stay native; the bridge does not fetch arbitrary URLs.
func (e *engine) mergeBridgeLinks(m *mergeRun) {
	if e.o.Crypter != nil || e.o.UserID == "" {
		return
	} // do not send plaintext from encrypted accounts
	for p, task := range e.tn.taskOf {
		n := e.tn.notes[p]
		if n == nil || n.skip || e.tn.set.archived(n.f) || (!e.app.Get("task", task).Live() && !e.fresh["task:"+task]) {
			continue
		}
		body := m.av.text("task", task, "description")
		if b := e.bodies["task"][task]; b != nil {
			if text, ok := b["description"].(string); ok {
				body = text
			}
		}
		want := map[string]bool{}
		if e.o.ObsidianVaultName != "" {
			for _, match := range uriBodyRE.FindAllStringSubmatch(body, -1) {
				if l, ok := origin.ParseObsidianURL(match[2]); ok && l.Vault == e.o.ObsidianVaultName {
					want[match[2]] = true
				}
			}
		}
		if tnScalarList(n.f, bridgeLinksKey) {
			for _, raw := range n.f.strings(bridgeLinksKey) {
				if validBridgeLink(raw) {
					want[raw] = true
				}
			}
		}
		// Existing native links are reused by URL, including on migration.
		for _, id := range e.app.IDs("attachment") {
			r := e.app.Get("attachment", id)
			if r.Str("task_id") != task || r.Str("comment_id") != "" {
				continue
			}
			raw := r.Str("url")
			if r.Live() {
				if id == bridgeAttachmentID(task, raw) && !want[raw] && r.Str("author_id") == e.o.UserID && rowEqual(r, e.base.Get("attachment", id)) && tnScalarList(n.f, bridgeLinksKey) {
					e.body("attachment", id)["deleted_at"] = e.nowMS()
				}
				delete(want, raw)
			}
			if id == bridgeAttachmentID(task, raw) && !r.Live() {
				delete(want, raw)
			}
		}
		for _, raw := range sortedKeys(want) {
			id := bridgeAttachmentID(task, raw)
			if e.app.Get("attachment", id) != nil {
				continue
			}
			b := e.body("attachment", id)
			b["task_id"], b["author_id"], b["name"], b["mime"] = task, e.o.UserID, bridgeLinkName(raw), "text/uri-list"
			b["url"], b["size"], b["created_at"], b["deleted_at"] = raw, 0, e.nowMS(), nil
			e.fresh["attachment:"+id] = true
		}
	}
}

// A native URL attachment that is not already represented in the description
// is exposed separately. Keep unknown/non-URL entries, and never write
// arbitrary binary attachments or credentials into the Vault.
func (e *engine) bridgeLinkEdits(v *view, f *Front, task string, edit func(string, []string)) {
	if e.o.Crypter != nil || !tnScalarList(f, bridgeLinksKey) {
		return
	}
	body := v.text("task", task, "description")
	var out []string
	want := map[string]bool{}
	for _, id := range v.s.IDs("attachment") {
		r := v.s.Get("attachment", id)
		if !r.Live() || r.Str("task_id") != task || r.Str("comment_id") != "" {
			continue
		}
		raw := r.Str("url")
		if validBridgeLink(raw) && !strings.Contains(body, "("+raw+")") {
			want[raw] = true
		}
	}
	for _, raw := range f.strings(bridgeLinksKey) {
		if want[raw] || !validBridgeLink(raw) {
			out = append(out, raw)
			delete(want, raw)
		}
	}
	out = append(out, sortedKeys(want)...)
	if !equalStrings(out, f.strings(bridgeLinksKey)) {
		if len(out) == 0 {
			edit(bridgeLinksKey, nil)
		} else {
			edit(bridgeLinksKey, fmListLines(bridgeLinksKey, out, f.get(bridgeLinksKey)))
		}
	}
}
