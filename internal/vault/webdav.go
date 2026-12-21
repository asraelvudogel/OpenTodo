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
	u, err := d.parse(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(d.Username, d.Password)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := d.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	copy := *c
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return copy.Do(req)
}
func davStatus(r *http.Response, allowed ...int) error {
	for _, s := range allowed {
		if r.StatusCode == s {
			return nil
		}
	}
	return fmt.Errorf("WebDAV %s: HTTP %d", r.Request.Method, r.StatusCode)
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
	return len(e) >= 2 && e[0] == '"' && e[len(e)-1] == '"' && !strings.ContainsAny(e, "\r\n")
}
func (d DAV) get(ctx context.Context, raw string) (davFile, bool, error) {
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
	tag := r.Header.Get("ETag")
	if !strongETag(tag) {
		return davFile{}, false, fmt.Errorf("WebDAV resource is missing a strong ETag")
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

func (d DAV) snapshot(ctx context.Context) (davSnapshot, error) {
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
			f, exists, err := d.get(ctx, target)
			if err != nil {
				return err
			}
			if !exists || f.ETag != etag {
				return fmt.Errorf("WebDAV changed during inventory")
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
		err = fmt.Errorf("configured TaskNotes settings file not found")
	}
	if err == nil && !json.Valid(f.Data) {
		err = fmt.Errorf("invalid TaskNotes settings JSON")
	}
	return f, err
}

type davMutation struct {
	Path   string
	Before *davFile
	After  *[]byte
}
type davJournal struct {
	Binding   string
	State     []byte
	Mutations []davMutation
	Conflicts []byte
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
	raw, err := d.resource(m.Path)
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
		if !exists || cur.ETag != m.Before.ETag || !bytes.Equal(cur.Data, m.Before.Data) {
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

func (o DAVOptions) publish(ctx context.Context, j davJournal) error {
	if j.Binding != o.binding() {
		return fmt.Errorf("pending journal belongs to another account or folder")
	}
	for _, m := range j.Mutations {
		if m.After == nil && m.Before != nil {
			if err := writeAtomic(filepath.Join(o.DataDir, "deleted", hashOf(m.Before.Data)+".md"), m.Before.Data); err != nil {
				return err
			}
		}
		if err := applyDAVMutation(ctx, o.DAV, m); err != nil {
			return err
		}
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
	return os.Remove(filepath.Join(o.DataDir, "pending.json"))
}

// SyncDAV runs the existing engine against a private per-cycle snapshot. Only
// conditional HTTP operations publish changed task files. State is committed
// last; an interrupted publish resumes before the next snapshot.
func SyncDAV(ctx context.Context, o DAVOptions) (*Report, error) {
	if o.Sync.ReadOnly {
		return nil, fmt.Errorf("WebDAV mode supports dry-run, not read-only")
	}
	if o.Sync.MaxDeletes < 0 {
		return nil, fmt.Errorf("invalid deletion limit")
	}
	if o.DAV.Username == "" || o.DAV.Password == "" || o.DataDir == "" || o.UserID == "" {
		return nil, fmt.Errorf("missing required bridge configuration")
	}
	if _, err := o.DAV.parse(o.DAV.Root); err != nil {
		return nil, err
	}
	if !o.Sync.DryRun {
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
			return nil, fmt.Errorf("pending publish exists; dry run cannot resume it")
		}
		var j davJournal
		if err = json.Unmarshal(b, &j); err != nil {
			return nil, err
		}
		if err = o.publish(ctx, j); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	before, err := o.DAV.snapshot(ctx)
	if err != nil {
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
	for _, p := range st.TaskNotes.Notes {
		if f, ok := before[p]; ok && !set.isTaskNote(ParseFront(string(f.Data))) {
			return nil, fmt.Errorf("tracked TaskNote no longer has valid task identity: %s", p)
		}
	}
	opts := o.Sync
	opts.Dir, opts.State, opts.TaskNotesOnly = stage, st, true
	opts.UserID = o.UserID
	opts.Settled = func() bool {
		current, e := o.DAV.snapshot(ctx)
		if e != nil || len(current) != len(before) {
			return false
		}
		for p, f := range before {
			if current[p].ETag != f.ETag || !bytes.Equal(current[p].Data, f.Data) {
				return false
			}
		}
		cfg, e := o.DAV.settings(ctx)
		return e == nil && cfg.ETag == settings.ETag && bytes.Equal(cfg.Data, settings.Data)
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
	j := davJournal{Binding: o.binding(), State: state}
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
	if deletes > opts.MaxDeletes {
		return nil, fmt.Errorf("WebDAV deletion cap exceeded")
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
	j.Conflicts, _ = os.ReadFile(filepath.Join(stage, tnConflictFile))
	raw, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	if err = writeAtomic(journalPath, raw); err != nil {
		return nil, err
	}
	if err = o.publish(ctx, j); err != nil {
		return nil, err
	}
	return rep, nil
}
