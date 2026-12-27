package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// DAV is a direct WebDAV client. The URL is the existing task folder, not the
// vault root. No remote directory is created, and redirects are not followed.
type DAV struct {
	Root, SettingsURL, Username, Password string
	ArchiveURL                            string
	exclude                               string
	local                                 *localVault
	Client                                *http.Client
	// Only for loopback test servers. Real connections require HTTPS.
	allowHTTP bool
}
type davFile struct {
	ETag string
	Data []byte
}
type davSnapshot map[string]davFile

func (d DAV) parse(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(d.allowHTTP && u.Scheme == "http")) {
		return nil, fmt.Errorf("WebDAV requires an HTTPS URL without embedded credentials, query or fragment")
	}
	return u, nil
}
func (d DAV) request(ctx context.Context, method, raw string, body []byte, headers map[string]string) (*http.Response, error) {
	if d.local != nil {
		return d.local.mutate(ctx, method, raw, body, headers)
	}
	u, err := d.parse(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(d.Username, d.Password)
	// Avoid Go's implicit gzip negotiation and ask intermediaries not to
	// transform or serve stale representations of mutable DAV resources.
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache, no-transform")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := d.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	copy := *c
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// Only idempotent reads are retried. Never blindly replay a PUT, MOVE
	// or DELETE: their outcome may be unknown and journal recovery must
	// verify content and original ETags.
	if method != "GET" && method != "PROPFIND" {
		return copy.Do(req)
	}
	for attempt := 0; ; attempt++ {
		r, err := copy.Do(req)
		if attempt == 2 || ctx.Err() != nil || (err == nil && r.StatusCode != 502 && r.StatusCode != 503 && r.StatusCode != 504) {
			return r, err
		}
		if r != nil {
			r.Body.Close()
		}
		timer := time.NewTimer(time.Duration(250<<attempt) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		req = req.Clone(ctx)
		req.Body, _ = req.GetBody()
	}
}

type davHTTPError struct {
	Method, Path string
	Status       int
}

func (e *davHTTPError) Error() string {
	return fmt.Sprintf("WebDAV %s %s: HTTP %d %s", e.Method, e.Path, e.Status, http.StatusText(e.Status))
}
func davStatus(r *http.Response, allowed ...int) error {
	for _, s := range allowed {
		if r.StatusCode == s {
			return nil
		}
	}
	return &davHTTPError{r.Request.Method, r.Request.URL.EscapedPath(), r.StatusCode}
}
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		return nil, fmt.Errorf("WebDAV response exceeds %d bytes", limit)
	}
	return b, err
}
func (d DAV) resource(rel string) (string, error) {
	u, err := d.parse(d.Root)
	if err != nil {
		return "", err
	}
	if rel != "" && (!fs.ValidPath(rel) || strings.Contains(rel, "\\") || rel == ".") {
		return "", fmt.Errorf("invalid WebDAV relative path")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + rel
	u.RawPath = ""
	return u.String(), nil
}
func strongETag(e string) bool {
	if len(e) < 2 || e[0] != '"' || e[len(e)-1] != '"' {
		return false
	}
	// RFC 9110 etagc: exclude quotes, spaces and control characters.
	for i := 1; i < len(e)-1; i++ {
		if e[i] < 0x21 || e[i] == '"' || e[i] == 0x7f {
			return false
		}
	}
	return true
}
func (d DAV) get(ctx context.Context, raw string) (davFile, bool, error) {
	if d.local != nil {
		return d.local.get(raw)
	}
	r, err := d.request(ctx, "GET", raw, nil, nil)
	if err != nil {
		return davFile{}, false, err
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return davFile{}, false, nil
	}
	if err = davStatus(r, 200); err != nil {
		return davFile{}, false, err
	}
	if enc := r.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return davFile{}, false, fmt.Errorf("WebDAV GET %s: unexpected Content-Encoding %q despite identity request", r.Request.URL.EscapedPath(), enc)
	}
	tag := ""
	if tags := r.Header.Values("ETag"); len(tags) == 1 {
		tag = tags[0]
	}
	b, err := readLimited(r.Body, MaxFileBytes)
	return davFile{tag, b}, true, err
}

type davMulti struct {
	Responses []struct {
		Href   string `xml:"href"`
		Status string `xml:"status"`
		Props  []struct {
			Status string `xml:"status"`
			Prop   struct {
				ETag       string    `xml:"getetag"`
				Collection *struct{} `xml:"resourcetype>collection"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

// fileETag reads the actual WebDAV validator, not a validator synthesized
// by an HTTP intermediary. A Depth:0 response must refer to the exact file.
func (d DAV) fileETag(ctx context.Context, raw string) (string, error) {
	u, err := d.parse(raw)
	if err != nil {
		return "", err
	}
	r, err := d.request(ctx, "PROPFIND", raw, []byte(`<d:propfind xmlns:d="DAV:"><d:prop><d:getetag/><d:resourcetype/></d:prop></d:propfind>`), map[string]string{"Depth": "0", "Content-Type": "application/xml"})
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if err := davStatus(r, 207); err != nil {
		return "", err
	}
	b, err := readLimited(r.Body, 1<<20)
	if err != nil {
		return "", err
	}
	var listing davMulti
	if err := xml.Unmarshal(b, &listing); err != nil {
		return "", err
	}
	if len(listing.Responses) != 1 {
		return "", fmt.Errorf("WebDAV PROPFIND %s: expected one file response", u.EscapedPath())
	}
	item := listing.Responses[0]
	h, err := url.Parse(item.Href)
	if err != nil || h.Path != u.Path || (h.Host != "" && (h.Host != u.Host || h.Scheme != u.Scheme)) || h.User != nil || h.RawQuery != "" || h.Fragment != "" {
		return "", fmt.Errorf("WebDAV PROPFIND %s: unexpected file href", u.EscapedPath())
	}
	if item.Status != "" && !strings.Contains(item.Status, " 200 ") {
		return "", fmt.Errorf("WebDAV PROPFIND %s: file status %s", u.EscapedPath(), item.Status)
	}
	var tag string
	for _, p := range item.Props {
		if !strings.Contains(p.Status, " 200 ") {
			continue
		}
		if p.Prop.Collection != nil {
			return "", fmt.Errorf("WebDAV PROPFIND %s: expected file, not directory", u.EscapedPath())
		}
		if p.Prop.ETag != "" {
			if tag != "" && tag != p.Prop.ETag {
				return "", fmt.Errorf("WebDAV PROPFIND %s: conflicting ETags", u.EscapedPath())
			}
			tag = p.Prop.ETag
		}
	}
	return tag, nil
}

// davInventoryMismatch distinguishes validator disagreement from transport errors.
type davInventoryMismatch struct {
	raw, listed, observed string
}

func (e *davInventoryMismatch) Error() string {
	return fmt.Sprintf("WebDAV %s: ETag changed during inventory (listed=%q observed=%q)", e.raw, e.listed, e.observed)
}

// readTask accepts reads without strong HTTP validators. If a strong DAV
// validator was seen before the read, confirm it afterwards before using it
// for a write. Never strip W/ or invent a validator from the content.
func (d DAV) readTask(ctx context.Context, raw, listed string) (davFile, bool, error) {
	f, exists, err := d.get(ctx, raw)
	if err != nil || !exists {
		return f, exists, err
	}
	if strongETag(listed) {
		if strongETag(f.ETag) {
			if f.ETag != listed {
				return davFile{}, false, &davInventoryMismatch{raw, listed, f.ETag}
			}
		} else {
			confirmed, err := d.fileETag(ctx, raw)
			if err != nil {
				return davFile{}, false, err
			}
			if strongETag(confirmed) {
				if confirmed != listed {
					return davFile{}, false, &davInventoryMismatch{raw, listed, confirmed}
				}
				f.ETag = listed
			}
		}
	}
	return f, true, nil
}

// readInventoryTask alone may discard a stale directory listing. Mutation and
// journal replay must continue to use the original strong validator.
func (d DAV) readInventoryTask(ctx context.Context, raw, listed string) (davFile, bool, error) {
	f, exists, err := d.readTask(ctx, raw, listed)
	var mismatch *davInventoryMismatch
	if !errors.As(err, &mismatch) {
		return f, exists, err
	}
	var before, after, got string
	for attempt := 0; attempt < 2; attempt++ {
		before, err = d.fileETag(ctx, raw)
		if err != nil {
			return davFile{}, false, err
		}
		f, exists, err = d.get(ctx, raw)
		if err != nil {
			return davFile{}, false, err
		}
		if !exists {
			return davFile{}, false, fmt.Errorf("WebDAV %s: file disappeared during inventory", raw)
		}
		got = f.ETag
		after, err = d.fileETag(ctx, raw)
		if err != nil {
			return davFile{}, false, err
		}
		if strongETag(before) && before == got && got == after {
			return f, true, nil
		}
	}
	return davFile{}, false, fmt.Errorf("%w; revalidation failed (probe_before=%q GET=%q probe_after=%q)", mismatch, before, got, after)
}

func (d DAV) snapshot(ctx context.Context) (davSnapshot, error) {
	if d.local != nil {
		return d.local.snapshot(ctx, d)
	}
	out := davSnapshot{}
	entries := 0
	var total int
	root, err := d.parse(d.Root)
	if err != nil {
		return nil, err
	}
	// Depth:1 recursively works with Nextcloud, which can reject Depth:infinity.
	var walk func(string, int) error
	walk = func(folder string, depth int) error {
		if depth > 32 {
			return fmt.Errorf("WebDAV nesting limit exceeded")
		}
		raw, err := d.resource(folder)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(raw, "/") {
			raw += "/"
		}
		r, err := d.request(ctx, "PROPFIND", raw, []byte(`<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:getetag/><d:resourcetype/></d:prop></d:propfind>`), map[string]string{"Depth": "1", "Content-Type": "application/xml"})
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if err = davStatus(r, 207); err != nil {
			return err
		}
		b, err := readLimited(r.Body, 16<<20)
		if err != nil {
			return err
		}
		var listing davMulti
		if err = xml.Unmarshal(b, &listing); err != nil {
			return err
		}
		self := false
		base := strings.TrimRight(root.Path, "/") + "/"
		for _, item := range listing.Responses {
			entries++
			if entries > MaxTasks*3 {
				return fmt.Errorf("WebDAV entry limit exceeded")
			}
			h, err := url.Parse(item.Href)
			if err != nil {
				return err
			}
			if h.Host != "" && (h.Host != root.Host || h.Scheme != root.Scheme) {
				return fmt.Errorf("foreign WebDAV href")
			}
			hp := strings.TrimRight(h.Path, "/")
			expected := strings.TrimRight(base+folder, "/")
			if item.Status != "" && !strings.Contains(item.Status, " 200 ") {
				return fmt.Errorf("incomplete WebDAV response")
			}
			ok := false
			collection := false
			etag := ""
			for _, p := range item.Props {
				if strings.Contains(p.Status, " 200 ") {
					ok = true
					collection = collection || p.Prop.Collection != nil
					if p.Prop.ETag != "" {
						etag = p.Prop.ETag
					}
				}
			}
			if !ok {
				return fmt.Errorf("incomplete WebDAV properties")
			}
			if hp == expected {
				if !collection {
					return fmt.Errorf("WebDAV target is not a collection")
				}
				self = true
				continue
			}
			if !strings.HasPrefix(hp, expected+"/") {
				return fmt.Errorf("WebDAV href outside requested folder")
			}
			name := strings.TrimPrefix(hp, expected+"/")
			if strings.Contains(name, "/") || !fs.ValidPath(name) || strings.Contains(name, "\\") || name == "." {
				return fmt.Errorf("invalid child href")
			}
			if strings.HasPrefix(name, ".") {
				continue
			}
			rel := path.Join(folder, name)
			if rel == d.exclude {
				continue
			}
			if collection {
				if err = walk(rel, depth+1); err != nil {
					return err
				}
				continue
			}
			if !strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".conflict.md") {
				continue
			}
			if _, exists := out[rel]; exists {
				return fmt.Errorf("duplicate WebDAV href")
			}
			target, err := d.resource(rel)
			if err != nil {
				return err
			}
			f, exists, err := d.readInventoryTask(ctx, target, etag)
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("WebDAV GET %s: resource disappeared during inventory (HTTP 404)", rel)
			}
			total += len(f.Data)
			if total > 128<<20 {
				return fmt.Errorf("WebDAV snapshot exceeds 128 MiB")
			}
			out[rel] = f
		}
		if !self {
			return fmt.Errorf("WebDAV listing lacks collection response")
		}
		return nil
	}
	if err = walk("", 0); err != nil {
		return nil, err
	}
	return out, nil
}

func (d DAV) settings(ctx context.Context) (davFile, error) {
	if d.SettingsURL == "" {
		return davFile{}, nil
	}
	a, err := d.parse(d.Root)
	if err != nil {
		return davFile{}, err
	}
	b, err := d.parse(d.SettingsURL)
	if err != nil {
		return davFile{}, err
	}
	if a.Scheme != b.Scheme || a.Host != b.Host {
		return davFile{}, fmt.Errorf("settings URL must have the same origin as task folder")
	}
	f, exists, err := d.get(ctx, d.SettingsURL)
	if err == nil && !exists {
		err = fmt.Errorf("WebDAV GET %s: configured TaskNotes settings file not found (HTTP 404)", b.EscapedPath())
	}
	if err == nil && !json.Valid(f.Data) {
		err = fmt.Errorf("WebDAV GET %s: invalid TaskNotes settings JSON", b.EscapedPath())
	}
	return f, err
}

type davMutation struct {
	Path   string
	MoveTo string `json:",omitempty"`
	Before *davFile
	After  *[]byte
}
type davJournal struct {
	Binding    string
	ArchiveURL string `json:",omitempty"`
	State      []byte
	Mutations  []davMutation
	Conflicts  []byte
	Report     *Report `json:",omitempty"`
}
type DAVOptions struct {
	DAV                              DAV
	DataDir, Profile, Server, UserID string
	Sync                             Options
}

func (d DAVOptions) binding() string {
	return d.DAV.Root + "\n" + d.DAV.SettingsURL + "\n" + d.DAV.Username + "\n" + d.Server + "\n" + d.UserID
}
func applyDAVMutation(ctx context.Context, d DAV, m davMutation) error {
	raw, err := d.bridgeResource(m.Path)
	if err != nil {
		return err
	}
	cur, exists, err := d.get(ctx, raw)
	if err != nil {
		return err
	}
	if m.After == nil && !exists {
		return nil
	}
	if m.After != nil && exists && bytes.Equal(cur.Data, *m.After) {
		return nil
	}
	headers := map[string]string{}
	if m.Before == nil {
		if exists {
			return fmt.Errorf("WebDAV conflict: new path already exists: %s", m.Path)
		}
		headers["If-None-Match"] = "*"
	} else {
		if !strongETag(m.Before.ETag) {
			return fmt.Errorf("WebDAV conflict: %s has no recorded strong ETag; refusing mutation, pending journal retained", m.Path)
		}
		if exists && !strongETag(cur.ETag) {
			// A proxy may have weakened the GET ETag. Get the live DAV
			// validator, then read the file again and verify it afterwards.
			listed, err := d.fileETag(ctx, raw)
			if err != nil {
				return err
			}
			if !strongETag(listed) {
				return fmt.Errorf("WebDAV conflict: %s has no current strong ETag; refusing mutation, pending journal retained", m.Path)
			}
			cur, exists, err = d.readTask(ctx, raw, listed)
			if err != nil {
				return err
			}
		}
		if !exists || !strongETag(cur.ETag) || cur.ETag != m.Before.ETag || !bytes.Equal(cur.Data, m.Before.Data) {
			return fmt.Errorf("WebDAV conflict: %s changed; pending journal retained", m.Path)
		}
		headers["If-Match"] = m.Before.ETag
	}
	method := "DELETE"
	var data []byte
	if m.After != nil {
		method = "PUT"
		data = *m.After
		headers["Content-Type"] = "text/markdown; charset=utf-8"
	}
	r, err := d.request(ctx, method, raw, data, headers)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	return davStatus(r, 200, 201, 204)
}

func (o DAVOptions) publish(ctx context.Context, j davJournal, raw []byte) error {
	if j.Binding != o.binding() {
		return fmt.Errorf("pending journal belongs to another account or folder")
	}
	if j.ArchiveURL != "" {
		cfg, err := o.DAV.settings(ctx)
		if err != nil {
			return err
		}
		resolved, err := o.DAV.resolveArchive(cfg.Data)
		if err != nil {
			return err
		}
		if resolved != j.ArchiveURL {
			return fmt.Errorf("archive configuration changed with pending journal")
		}
		o.DAV.ArchiveURL = j.ArchiveURL
	} else {
		o.DAV.ArchiveURL = ""
	} // legacy journal always addressed the active folder
	if err := o.publishMutations(ctx, j, raw); err != nil {
		return err
	}
	if len(j.Conflicts) > 0 {
		name := filepath.Join(o.DataDir, "conflicts", hashOf(j.Conflicts)+".md")
		if err := writeAtomic(name, j.Conflicts); err != nil {
			return err
		}
	}
	if err := writeAtomic(StatePath(o.DataDir), j.State); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(o.DataDir, "pending.json")); err != nil {
		return err
	}
	// Remove progress only after the journal is no longer pending.
	return removeDAVProgress(o.DataDir)
}

// SyncDAV runs the existing engine against a private per-cycle snapshot. Only
// conditional HTTP operations publish changed task files. State is committed
// last; an interrupted publish resumes before the next snapshot.
func SyncDAV(ctx context.Context, o DAVOptions) (*Report, error) {
	if o.Sync.ReadOnly {
		return nil, fmt.Errorf("bridge mode supports dry-run, not read-only")
	}
	if o.Sync.MaxDeletes < 0 {
		return nil, fmt.Errorf("invalid deletion limit")
	}
	if (o.DAV.local == nil && (o.DAV.Username == "" || o.DAV.Password == "")) || o.DataDir == "" || o.UserID == "" {
		return nil, fmt.Errorf("missing required bridge configuration")
	}
	if _, err := o.DAV.parse(o.DAV.Root); err != nil {
		return nil, err
	}
	if o.DAV.local != nil {
		o.DAV.local.writable = !o.Sync.DryRun
	}
	if !o.Sync.DryRun {
		if err := o.DAV.checkLocalWritable(ctx); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(o.DataDir, 0700); err != nil {
			return nil, err
		}
	}
	bindingPath := filepath.Join(o.DataDir, "binding")
	binding, err := os.ReadFile(bindingPath)
	if err == nil && string(binding) != o.binding() {
		return nil, fmt.Errorf("state belongs to another account or folder")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if errors.Is(err, os.ErrNotExist) && !o.Sync.DryRun {
		if err = writeAtomic(bindingPath, []byte(o.binding())); err != nil {
			return nil, err
		}
	}
	journalPath := filepath.Join(o.DataDir, "pending.json")
	if b, err := os.ReadFile(journalPath); err == nil {
		if o.Sync.DryRun {
			return nil, fmt.Errorf("pending journal exists; dry run cannot resume it")
		}
		var j davJournal
		if err = json.Unmarshal(b, &j); err != nil {
			return nil, err
		}
		if err = o.publish(ctx, j, b); err != nil {
			return nil, err
		}
		// Report the finally published cycle, not a second unrelated snapshot.
		// Old journals have no report; resume them with the original behavior.
		if j.Report != nil {
			return j.Report, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	settings, err := o.DAV.settings(ctx)
	if err != nil {
		return nil, err
	}
	st, err := LoadState(o.DataDir)
	if errors.Is(err, ErrNotVault) {
		st = NewTaskNotesState(o.Profile, o.Server)
		// Persist the device before any server writes, so interrupted runs use
		// the same deterministic task and operation IDs.
		if !o.Sync.DryRun {
			if err = st.Save(o.DataDir); err != nil {
				return nil, err
			}
		}
	} else if err != nil {
		return nil, err
	}
	if st.TaskNotes == nil || st.TaskNotes.Folder != "Tasks" {
		return nil, fmt.Errorf("not a dedicated TaskNotes WebDAV state")
	}
	archive, err := o.DAV.resolveArchive(settings.Data)
	if err != nil {
		return nil, err
	}
	if st.TaskNotes.ArchiveRoot != "" && st.TaskNotes.ArchiveRoot != archive {
		return nil, fmt.Errorf("archive configuration changed: review existing state before changing archive folder")
	}
	o.DAV.ArchiveURL = archive
	st.TaskNotes.ArchiveRoot = archive
	before, err := o.DAV.bridgeSnapshot(ctx, st.TaskNotes, o.Sync.DeletionPolicy != nil)
	if err != nil {
		return nil, err
	}
	// A successful listing alone is not proof of disappearance: independently
	// check each absent tracked archive resource and repeat at preflight.
	missingArchivePaths := map[string]string{}
	if o.Sync.DeletionPolicy != nil {
		for id := range st.TaskNotes.ArchiveOrigins {
			p := st.TaskNotes.Notes[id]
			if _, present := before[p]; !present && p != "" {
				missingArchivePaths[id] = p
			}
		}
	}
	verifyMissing := func(id string) error {
		p, ok := missingArchivePaths[id]
		if !ok { return fmt.Errorf("purge conflict: no confirmed absent archive path") }
		resource, err := o.DAV.bridgeResource(p)
		if err != nil { return err }
		_, exists, err := o.DAV.get(ctx, resource)
		if err != nil { return err }
		if exists { return fmt.Errorf("archive inventory incomplete: tracked resource still exists") }
		return nil
	}
	checkMissing := func() error {
		for id := range missingArchivePaths {
			if err := verifyMissing(id); err != nil { return err }
		}
		return nil
	}
	if err := checkMissing(); err != nil { return nil, err }
	stage, err := os.MkdirTemp("", "ot-tasknotes-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	tasks := filepath.Join(stage, "Tasks")
	if err = os.Mkdir(tasks, 0700); err != nil {
		return nil, err
	}
	for p, f := range before {
		if err = writeAtomic(filepath.Join(tasks, filepath.FromSlash(p)), f.Data); err != nil {
			return nil, err
		}
	}
	if settings.Data != nil {
		if err = writeAtomic(filepath.Join(stage, filepath.FromSlash(tnSettingsFile)), settings.Data); err != nil {
			return nil, err
		}
	}
	// Missing/empty or malformed previously tracked files must not become
	// deletions solely because a client is performing a partial save.
	set, _, err := LoadTNSettings(tasks)
	if err != nil {
		return nil, err
	}
	if o.Sync.TaskNotesImportOrphans && !st.Initialized {
		// Identity migration necessarily updates Markdown. Refuse before any
		// server-side creation when the original cannot be safely replaced.
		for p, f := range before {
			front := ParseFront(string(f.Data))
			if !archivePath(p) && set.isTaskNote(front) && !set.archived(front) && front.str(keyID) != "" && !strongETag(f.ETag) {
				return nil, fmt.Errorf("orphan migration refused: %s has no strong ETag for conditional identity replacement", p)
			}
		}
	}
	holds, err := taskNoteHolds(st.TaskNotes, set, before)
	if err != nil {
		return nil, err
	}
	st.TaskNotes.Quarantined = holds
	opts := o.Sync
	opts.VerifyPurgeAbsence = verifyMissing
	opts.TaskNotesHolds = holds
	opts.Dir, opts.State, opts.TaskNotesOnly = stage, st, true
	opts.UserID = o.UserID
	opts.TaskNotesArchive = archive != ""
	// Both configured URLs identify the same vault root when the settings
	// URL uses the normal .obsidian path. Never inventory the rest of the vault.
	if o.DAV.SettingsURL != "" {
		root, _ := o.DAV.parse(o.DAV.Root)
		cfg, err := o.DAV.parse(o.DAV.SettingsURL)
		if err == nil && root.Host == cfg.Host && strings.HasSuffix(cfg.Path, "/"+tnSettingsFile) {
			prefix := strings.TrimSuffix(cfg.Path, tnSettingsFile)
			if strings.HasPrefix(root.Path, prefix) {
				opts.TaskNotesVaultPath = strings.Trim(strings.TrimPrefix(root.Path, prefix), "/")
			}
		}
	}
	opts.Settled = func() bool {
		current, e := o.DAV.bridgeSnapshot(ctx, st.TaskNotes, o.Sync.DeletionPolicy != nil)
		if e != nil || len(current) != len(before) {
			return false
		}
		for p, f := range before {
			now, exists := current[p]
			if !exists || now.ETag != f.ETag || !bytes.Equal(now.Data, f.Data) {
				return false
			}
		}
		cfg, e := o.DAV.settings(ctx)
		// Settings are never written; a byte comparison is sufficient even
		// when an intermediary changes the form of its ETag.
		return e == nil && bytes.Equal(cfg.Data, settings.Data) && checkMissing() == nil
	}
	rep, err := Sync(ctx, opts)
	if err != nil {
		return nil, err
	}
	if opts.DryRun {
		return rep, nil
	}
	state, err := os.ReadFile(StatePath(stage))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("snapshot changed during sync; retrying next cycle")
	}
	if err != nil {
		return nil, err
	}
	j := davJournal{Binding: o.binding(), State: state, ArchiveURL: archive}
	if rep.Bridge != nil {
		summary := *rep
		summary.Events, summary.Planned, summary.Files = nil, nil, nil
		j.Report = &summary
	}
	deletes := 0
	for _, p := range sortedKeys(before) {
		f := before[p]
		after, err := os.ReadFile(filepath.Join(tasks, filepath.FromSlash(p)))
		if errors.Is(err, os.ErrNotExist) {
			j.Mutations = append(j.Mutations, davMutation{Path: p, Before: &f})
			deletes++
			continue
		}
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(f.Data, after) {
			j.Mutations = append(j.Mutations, davMutation{Path: p, Before: &f, After: &after})
		}
	}

	err = filepath.WalkDir(tasks, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(tasks, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if _, ok := before[rel]; ok {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		j.Mutations = append(j.Mutations, davMutation{Path: rel, After: &b})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if archive != "" {
		j.Mutations, err = pairArchiveMoves(j.Mutations, opts.DeletionPolicy != nil)
		if err != nil {
			return nil, err
		}
	}
	deletes = 0
	for _, m := range j.Mutations {
		if m.After == nil {
			proven := false
			if opts.DeletionPolicy != nil {
				for _, event := range rep.Events {
					if event.Kind == "deleted" && event.File == "Tasks/"+m.Path { proven = true; break }
				}
			}
			if archivePath(m.Path) && !proven { return nil, fmt.Errorf("refusing to delete unconfirmed archive file") }
			if !proven { deletes++ }
		} else if opts.ArchivePolicy == nil && m.MoveTo != "" && archivePath(m.MoveTo) {
			deletes++
		}
	}
	if deletes > opts.MaxDeletes {
		return nil, fmt.Errorf("WebDAV deletion cap exceeded")
	}
	j.Conflicts, _ = os.ReadFile(filepath.Join(stage, tnConflictFile))
	raw, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	// A previous completed journal may have left its progress sidecar if
	// the process stopped between removing pending.json and the sidecar.
	// There is no outstanding journal at this point.
	if err = removeDAVProgress(o.DataDir); err != nil {
		return nil, err
	}
	if err = writeAtomic(journalPath, raw); err != nil {
		return nil, err
	}
	if err = o.publish(ctx, j, raw); err != nil {
		return nil, err
	}
	return rep, nil
}
