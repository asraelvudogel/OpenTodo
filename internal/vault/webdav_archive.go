package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Resolve only a static vault-relative archive folder, never a template,
// ancestor of Tasks, foreign account, or an arbitrary path derived from input.
func (d DAV) resolveArchive(settings []byte) (string, error) {
	var cfg struct {
		Move   bool   `json:"moveArchivedTasks"`
		Folder string `json:"archiveFolder"`
	}
	cfg.Folder = "TaskNotes/Archive"
	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &cfg); err != nil {
			return "", err
		}
	}
	raw := d.ArchiveURL
	if raw == "" && !cfg.Move {
		return "", nil
	}
	root, err := d.parse(d.Root)
	if err != nil {
		return "", err
	}
	if raw == "" {
		u, err := d.parse(d.SettingsURL)
		if err != nil {
			return "", fmt.Errorf("archive discovery requires settings URL or WEBDAV_ARCHIVE_URL")
		}
		folder := strings.Trim(cfg.Folder, "/")
		if !fs.ValidPath(folder) || folder == "." || strings.ContainsAny(folder, "\\{}") || !strings.HasSuffix(u.Path, "/"+tnSettingsFile) {
			return "", fmt.Errorf("unsupported TaskNotes archive folder; use WEBDAV_ARCHIVE_URL")
		}
		u.Path = strings.TrimSuffix(u.Path, tnSettingsFile) + folder + "/"
		u.RawPath = ""
		raw = u.String()
	}
	a, err := d.parse(raw)
	if err != nil {
		return "", err
	}
	rp, ap := strings.TrimRight(root.Path, "/"), strings.TrimRight(a.Path, "/")
	// Root and archive must belong to the same Nextcloud DAV user.
	if root.Host != a.Host || root.Scheme != a.Scheme || rp == ap || strings.HasPrefix(rp, ap+"/") || path.Clean(ap) != ap {
		return "", fmt.Errorf("unsafe archive URL: expected distinct folder on same WebDAV origin")
	}
	if d.SettingsURL != "" {
		cfgURL, err := d.parse(d.SettingsURL)
		if err != nil {
			return "", err
		}
		if strings.HasSuffix(cfgURL.Path, "/"+tnSettingsFile) && (!strings.HasPrefix(ap+"/", strings.TrimSuffix(cfgURL.Path, tnSettingsFile)) || !strings.HasPrefix(rp+"/", strings.TrimSuffix(cfgURL.Path, tnSettingsFile))) {
			return "", fmt.Errorf("archive URL outside configured vault")
		}
	}
	// When the server exposes account-scoped DAV paths, retain the account
	// fence. Other standards-compliant servers need not use that URL layout.
	account := func(p string) string {
		_, tail, ok := strings.Cut(p, "/dav/files/")
		if !ok {
			return ""
		}
		return strings.SplitN(tail, "/", 2)[0]
	}
	if account(rp) != account(ap) {
		return "", fmt.Errorf("archive URL targets another WebDAV account")
	}
	a.Path = ap + "/"
	a.RawPath = ""
	return a.String(), nil
}
func (d DAV) bridgeResource(p string) (string, error) {
	if archivePath(p) && d.ArchiveURL != "" {
		d.Root = d.ArchiveURL
		p = strings.TrimPrefix(p, archivePrefix)
	}
	return d.resource(p)
}
func (d DAV) bridgeSnapshot(ctx context.Context, tn *TaskNotesState, allowPurge ...bool) (davSnapshot, error) {
	if d.ArchiveURL == "" {
		return d.snapshot(ctx)
	}
	a := d
	a.Root = d.ArchiveURL
	ru, _ := d.parse(d.Root)
	au, _ := d.parse(a.Root)
	root := strings.TrimRight(ru.Path, "/") + "/"
	if strings.HasPrefix(au.Path, root) {
		d.exclude = strings.Trim(strings.TrimPrefix(au.Path, root), "/")
	}
	active, err := d.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	archived, err := a.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for p, f := range active {
		if archivePath(p) {
			return nil, fmt.Errorf("reserved archive staging path in tasks folder")
		}
		if id := ParseFront(string(f.Data)).str(keyID); id != "" {
			if seen[id] {
				return nil, fmt.Errorf("archive conflict: duplicate task ID")
			}
			seen[id] = true
		}
	}
	for p, f := range archived {
		id := ParseFront(string(f.Data)).str(keyID)
		if id != "" && seen[id] {
			return nil, fmt.Errorf("archive conflict: duplicate task ID across folders")
		}
		if id != "" {
			seen[id] = true
		}
		active[archivePrefix+p] = f // include unlinked files as collision fences
	}
	if len(allowPurge) > 0 && allowPurge[0] { return active, nil }
	for id, origin := range tn.ArchiveOrigins {
		if origin != "" && !seen[id] {
			return nil, fmt.Errorf("archive conflict: tracked archived note missing; recover file before syncing")
		}
	}
	return active, nil
}

func pairArchiveMoves(ms []davMutation, allowPurge ...bool) ([]davMutation, error) {
	var out []davMutation
	used := map[int]bool{}
	for i, m := range ms {
		if m.Before == nil || m.After != nil {
			continue
		}
		id := ParseFront(string(m.Before.Data)).str(keyID)
		if id == "" {
			continue
		}
		for j, n := range ms {
			if n.Before != nil || n.After == nil || archivePath(m.Path) == archivePath(n.Path) || ParseFront(string(*n.After)).str(keyID) != id {
				continue
			}
			if used[j] || used[i] {
				return nil, fmt.Errorf("archive conflict: ambiguous move")
			}
			if !strongETag(m.Before.ETag) {
				return nil, fmt.Errorf("archive MOVE requires strong source ETag")
			}
			out = append(out, davMutation{Path: m.Path, MoveTo: n.Path, Before: m.Before, After: n.After})
			used[i], used[j] = true, true
		}
	}
	for i, m := range ms {
		if !used[i] {
			if m.After == nil && archivePath(m.Path) && !(len(allowPurge) > 0 && allowPurge[0]) {
				return nil, fmt.Errorf("refusing to delete archive file")
			}
			out = append(out, m)
		}
	}
	return out, nil
}
func applyDAVMove(ctx context.Context, d DAV, m davMutation) error {
	if m.Before == nil || m.After == nil || !strongETag(m.Before.ETag) || archivePath(m.Path) == archivePath(m.MoveTo) {
		return fmt.Errorf("invalid archive MOVE journal")
	}
	src, err := d.bridgeResource(m.Path)
	if err != nil {
		return err
	}
	dst, err := d.bridgeResource(m.MoveTo)
	if err != nil {
		return err
	}
	source, exists, err := d.readTask(ctx, src, m.Before.ETag)
	if err != nil {
		return err
	}
	target, targetExists, err := d.get(ctx, dst)
	if err != nil {
		return err
	}
	if exists {
		if targetExists || source.ETag != m.Before.ETag || !bytes.Equal(source.Data, m.Before.Data) {
			return fmt.Errorf("archive conflict: source changed or destination exists; pending journal retained")
		}
		r, err := d.request(ctx, "MOVE", src, nil, map[string]string{"If-Match": m.Before.ETag, "Destination": dst, "Overwrite": "F"})
		if err != nil {
			return err
		}
		r.Body.Close()
		if err = davStatus(r, 201, 204); err != nil {
			return err
		}
		target, targetExists, err = d.get(ctx, dst)
		if err != nil {
			return err
		}
	}
	if !targetExists {
		return fmt.Errorf("archive conflict: MOVE destination missing")
	}
	if bytes.Equal(target.Data, *m.After) {
		return nil
	}
	if !bytes.Equal(target.Data, m.Before.Data) {
		return fmt.Errorf("archive conflict: moved file changed; pending journal retained")
	}
	if !strongETag(target.ETag) {
		tag, err := d.fileETag(ctx, dst)
		if err != nil {
			return err
		}
		target, targetExists, err = d.readTask(ctx, dst, tag)
		if err != nil {
			return err
		}
		if !targetExists || !bytes.Equal(target.Data, m.Before.Data) || !strongETag(target.ETag) {
			return fmt.Errorf("archive conflict: destination lacks a verified strong ETag")
		}
	}
	return applyDAVMutation(ctx, d, davMutation{Path: m.MoveTo, Before: &target, After: m.After})
}
