package vault

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// localVault uses the same snapshot/journal semantics as DAV, but never opens
// a network connection. Synthetic URLs serve only as resource identifiers.
type localVault struct {
	root     *os.Root
	mount    string
	info     fs.FileInfo
	host     string
	writable bool
}

func localRel(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.Contains(p, "\\")
}

// OpenLocalDAV pins an existing, dedicated vault. Settings and task directory
// must exist; nothing is created on an empty or accidentally missing mount.
func OpenLocalDAV(mount, tasks, settings, archive string) (DAV, func(), error) {
	var d DAV
	if !filepath.IsAbs(mount) || filepath.Clean(mount) == "/" || !localRel(tasks) || !localRel(settings) || strings.ContainsAny(tasks+settings+archive, "{}") || (archive != "" && !localRel(archive)) {
		return d, nil, fmt.Errorf("invalid local vault configuration: use absolute mount and relative vault paths")
	}
	info, err := os.Lstat(mount)
	if err != nil || !info.IsDir() {
		return d, nil, fmt.Errorf("local vault mount missing or not a directory")
	}
	root, err := os.OpenRoot(mount)
	if err != nil {
		return d, nil, err
	}
	closeRoot := func() { root.Close() }
	pinned, err := root.Stat(".")
	if err != nil || !os.SameFile(info, pinned) {
		closeRoot()
		return d, nil, fmt.Errorf("local vault mount changed")
	}
	identity, err := localRootIdentity(pinned)
	if err != nil {
		closeRoot()
		return d, nil, err
	}
	l := &localVault{root: root, mount: mount, info: pinned, host: "vault-" + hashOf([]byte(filepath.Clean(mount)+"\n"+identity))}
	d = DAV{Root: l.url(tasks) + "/", SettingsURL: l.url(settings), local: l}
	if archive != "" {
		d.ArchiveURL = l.url(archive) + "/"
	}
	if err := d.CheckLocalStorage(context.Background()); err != nil {
		closeRoot()
		return DAV{}, nil, err
	}
	return d, closeRoot, nil
}

func (l *localVault) url(rel string) string {
	return (&url.URL{Scheme: "https", Host: l.host, Path: "/vault/" + rel}).String()
}
func (l *localVault) rel(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host != l.host || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/vault/") {
		return "", fmt.Errorf("invalid local vault resource")
	}
	p := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/vault/"), "/")
	if !localRel(p) {
		return "", fmt.Errorf("unsafe local vault path")
	}
	return p, nil
}
func (l *localVault) verifyMount() error {
	info, err := os.Lstat(l.mount)
	if err != nil || !os.SameFile(l.info, info) {
		return fmt.Errorf("local vault mount changed or unavailable")
	}
	return nil
}

// os.Root prevents escape even if a concurrent process replaces a directory.
// Reject symlinks within the root as well: they otherwise alias task identities.
func (l *localVault) stat(p string) (fs.FileInfo, error) {
	if err := l.verifyMount(); err != nil {
		return nil, err
	}
	parts := strings.Split(p, "/")
	for i := range parts {
		info, err := l.root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) {
			return nil, fmt.Errorf("unsafe local vault path: symlink or non-directory")
		}
		if i == len(parts)-1 {
			return info, nil
		}
	}
	return nil, fmt.Errorf("invalid local vault path")
}
func (l *localVault) get(raw string) (davFile, bool, error) {
	p, err := l.rel(raw)
	if err != nil {
		return davFile{}, false, err
	}
	info, err := l.stat(p)
	if os.IsNotExist(err) {
		return davFile{}, false, nil
	}
	if err != nil {
		return davFile{}, false, err
	}
	if !info.Mode().IsRegular() {
		return davFile{}, false, fmt.Errorf("local vault resource is not a regular file")
	}
	f, err := l.root.Open(p)
	if err != nil {
		return davFile{}, false, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return davFile{}, false, fmt.Errorf("local file changed during inventory")
	}
	b, err := readLimited(f, MaxFileBytes)
	if err != nil {
		return davFile{}, false, err
	}
	after, err := l.stat(p)
	if err != nil || !os.SameFile(opened, after) || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return davFile{}, false, fmt.Errorf("local file changed during inventory")
	}
	return davFile{ETag: "\"" + hashOf(b) + "\"", Data: b}, true, nil
}
func (l *localVault) folder(raw string) error {
	p, err := l.rel(raw)
	if err != nil {
		return err
	}
	info, err := l.stat(p)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("local vault folder missing or inaccessible")
	}
	f, err := l.root.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.ReadDir(1)
	if err == io.EOF {
		return nil
	}
	return err
}

// Verify existing directories before a real sync can issue server-side ops.
func (d DAV) checkLocalWritable(ctx context.Context) error {
	if d.local == nil {
		return nil
	}
	cfg, err := d.settings(ctx)
	if err != nil {
		return err
	}
	a, err := d.resolveArchive(cfg.Data)
	if err != nil {
		return err
	}
	for _, raw := range []string{d.Root, a} {
		if raw == "" {
			continue
		}
		p, err := d.local.rel(raw)
		if err != nil {
			return err
		}
		if err := d.local.folder(raw); err != nil {
			return err
		}
		if err := localDirectoryWritable(d.local.root, p); err != nil {
			return fmt.Errorf("local vault folder not writable: %w", err)
		}
	}
	return nil
}

// CheckLocalBinding is read-only and lets health detect a changed mount
// even before the next sync. The full account binding is checked by SyncDAV.
func (d DAV) CheckLocalBinding(dataDir string) error {
	if d.local == nil {
		return fmt.Errorf("not a local vault")
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "binding"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(b), d.Root+"\n"+d.SettingsURL+"\n") {
		return fmt.Errorf("local vault binding changed")
	}
	return nil
}

func (d DAV) CheckLocalStorage(ctx context.Context) error {
	if d.local == nil {
		return fmt.Errorf("not a local vault")
	}
	if err := d.local.folder(d.Root); err != nil {
		return err
	}
	cfg, err := d.settings(ctx)
	if err != nil {
		return err
	}
	a, err := d.resolveArchive(cfg.Data)
	if err != nil {
		return err
	}
	if a != "" {
		return d.local.folder(a)
	}
	return nil
}
func (l *localVault) snapshot(ctx context.Context, d DAV) (davSnapshot, error) {
	base, err := l.rel(d.Root)
	if err != nil {
		return nil, err
	}
	out := davSnapshot{}
	entries, total := 0, 0
	var walk func(string, int) error
	walk = func(rel string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 32 {
			return fmt.Errorf("local vault nesting limit exceeded")
		}
		dir := path.Join(base, rel)
		info, err := l.stat(dir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("local vault folder missing or inaccessible")
		}
		if l.writable {
			if err := localDirectoryWritable(l.root, dir); err != nil {
				return fmt.Errorf("local task directory not writable: %w", err)
			}
		}
		f, err := l.root.Open(dir)
		if err != nil {
			return err
		}
		defer f.Close()
		for {
			children, readErr := f.ReadDir(128)
			for _, child := range children {
				entries++
				if entries > MaxTasks*3 {
					return fmt.Errorf("local vault entry limit exceeded")
				}
				name := child.Name()
				if strings.HasPrefix(name, ".") {
					continue
				}
				r := path.Join(rel, name)
				if r == d.exclude {
					continue
				}
				if !localRel(r) {
					return fmt.Errorf("invalid local vault child path")
				}
				if child.Type()&os.ModeSymlink != 0 {
					return fmt.Errorf("symlink in task folder; refusing inventory")
				}
				if child.IsDir() {
					if err := walk(r, depth+1); err != nil {
						return err
					}
					continue
				}
				if !strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".conflict.md") {
					continue
				}
				if !child.Type().IsRegular() {
					return fmt.Errorf("non-regular task file")
				}
				file, exists, err := l.get(l.url(path.Join(base, r)))
				if err != nil {
					return err
				}
				if !exists {
					return fmt.Errorf("local task disappeared during inventory")
				}
				total += len(file.Data)
				if total > 128<<20 {
					return fmt.Errorf("local vault snapshot exceeds 128 MiB")
				}
				out[r] = file
			}
			if readErr == io.EOF {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	if err := walk("", 0); err != nil {
		return nil, err
	}
	return out, nil
}

// mutate publishes only the methods the existing journal uses. Content is
// checked immediately before mutation; files are replaced atomically. Like
// ordinary local file syncing, non-cooperating writers have a tiny race
// between the final check and rename/unlink.
func (l *localVault) mutate(ctx context.Context, method, raw string, body []byte, headers map[string]string) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := l.rel(raw)
	if err != nil {
		return nil, err
	}
	response := func(code int) (*http.Response, error) {
		req, _ := http.NewRequest(method, raw, nil)
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil)), Request: req}, nil
	}
	match := func() (bool, error) {
		f, exists, err := l.get(raw)
		if err != nil {
			return false, err
		}
		if headers["If-None-Match"] == "*" {
			return !exists, nil
		}
		return exists && strongETag(headers["If-Match"]) && f.ETag == headers["If-Match"], nil
	}
	ok, err := match()
	if err != nil {
		return nil, err
	}
	if !ok {
		return response(412)
	}
	switch method {
	case "DELETE":
		if err := l.root.Remove(p); err != nil {
			return nil, err
		}
	case "MOVE":
		dst, err := l.rel(headers["Destination"])
		if err != nil || headers["Overwrite"] != "F" {
			return response(412)
		}
		if _, err := l.stat(dst); err == nil {
			return response(412)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		if ok, err := match(); err != nil {
			return nil, err
		} else if !ok {
			return response(412)
		}
		if err := localRenameExclusive(l.root, p, dst); err != nil {
			if os.IsExist(err) {
				return response(412)
			}
			return nil, err
		}
	case "PUT":
		mode := fs.FileMode(0600)
		if info, err := l.stat(p); err == nil {
			mode = info.Mode().Perm()
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		tmp := path.Join(path.Dir(p), fmt.Sprintf(".bridge-%x.tmp", random))
		f, err := l.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return nil, err
		}
		defer l.root.Remove(tmp)
		_, err = f.Write(body)
		if err == nil {
			err = f.Chmod(mode)
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		if ok, err := match(); err != nil {
			return nil, err
		} else if !ok {
			return response(412)
		}
		if headers["If-None-Match"] == "*" {
			err = localRenameExclusive(l.root, tmp, p)
		} else {
			err = l.root.Rename(tmp, p)
		}
		if os.IsExist(err) {
			return response(412)
		}
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported local vault mutation")
	}
	return response(204)
}
