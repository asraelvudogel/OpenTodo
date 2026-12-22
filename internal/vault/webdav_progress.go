package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// The immutable pending.json holds the content and final proposed state.
// This compact sidecar checkpoints publication without rewriting all Markdown
// and state for every file. Its digest fences each entry to that exact plan.
const davProgressFile = "pending-progress.json"

type davMutationProgress struct {
	Done     bool  `json:"done,omitempty"`
	Attempts int   `json:"attempts,omitempty"`
	RetryAt  int64 `json:"retry_at,omitempty"`
}
type davProgress struct {
	JournalHash string                `json:"journal_hash"`
	Entries     []davMutationProgress `json:"entries"`
}

func removeDAVProgress(dir string) error {
	err := os.Remove(filepath.Join(dir, davProgressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func loadDAVProgress(dir string, raw []byte, n int) (davProgress, error) {
	p := davProgress{JournalHash: hashOf(raw), Entries: make([]davMutationProgress, n)}
	b, err := os.ReadFile(filepath.Join(dir, davProgressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	} // v0.1.5 journal or first attempt
	if err != nil {
		return p, err
	}
	var saved davProgress
	if err := json.Unmarshal(b, &saved); err != nil {
		return p, fmt.Errorf("invalid pending journal progress: %w", err)
	}
	if saved.JournalHash != p.JournalHash || len(saved.Entries) != n {
		return p, fmt.Errorf("pending journal progress does not match pending.json; refusing publication")
	}
	for _, x := range saved.Entries {
		if x.Attempts < 0 || x.Attempts > 6 || (x.Attempts == 0) != (x.RetryAt == 0) || x.RetryAt < 0 || x.Done && x.Attempts != 0 {
			return p, fmt.Errorf("invalid pending journal progress entry")
		}
	}
	return saved, nil
}

func (p davProgress) save(dir string) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, davProgressFile), b)
}

// Validate the real decoded resource paths, not just staging names. A MOVE
// owns both source and destination, including when its final PUT is pending.
// No path can be published out of order if another mutation touches it.
func validateDAVMutationPaths(d DAV, ms []davMutation) error {
	used := map[string]bool{}
	for _, m := range ms {
		paths := []string{m.Path}
		if m.MoveTo != "" {
			paths = append(paths, m.MoveTo)
		}
		for _, name := range paths {
			if name == "" || archivePath(name) && d.ArchiveURL == "" {
				return fmt.Errorf("invalid pending journal mutation path")
			}
			raw, err := d.bridgeResource(name)
			if err != nil {
				return err
			}
			u, err := url.Parse(raw)
			if err != nil {
				return err
			}
			// Conservative for case-insensitive external storage.
			key := strings.ToLower(path.Clean(u.Path))
			if used[key] {
				return fmt.Errorf("pending journal conflict: overlapping resource paths")
			}
			used[key] = true
		}
	}
	for key := range used {
		for parent := path.Dir(key); parent != "/" && parent != "."; parent = path.Dir(parent) {
			if used[parent] {
				return fmt.Errorf("pending journal conflict: overlapping resource paths")
			}
		}
	}
	return nil
}

func (o DAVOptions) publishMutations(ctx context.Context, j davJournal, raw []byte) error {
	if err := validateDAVMutationPaths(o.DAV, j.Mutations); err != nil {
		return err
	}
	p, err := loadDAVProgress(o.DataDir, raw, len(j.Mutations))
	if err != nil {
		return err
	}
	now := o.Sync.Now
	if now == nil {
		now = time.Now
	}
	var firstLock error
	for i, m := range j.Mutations {
		if err := ctx.Err(); err != nil {
			return err
		}
		x := &p.Entries[i]
		if x.Done || x.RetryAt > now().Unix() {
			continue
		}
		if m.MoveTo != "" {
			err = applyDAVMove(ctx, o.DAV, m)
		} else {
			if m.After == nil && m.Before != nil {
				if err := writeAtomic(filepath.Join(o.DataDir, "deleted", hashOf(m.Before.Data)+".md"), m.Before.Data); err != nil {
					return err
				}
			}
			err = applyDAVMutation(ctx, o.DAV, m)
		}
		if err == nil {
			*x = davMutationProgress{Done: true}
		} else {
			var httpErr *davHTTPError
			if !errors.As(err, &httpErr) || httpErr.Status != http.StatusLocked {
				return err
			}
			if firstLock == nil {
				firstLock = err
			}
			x.Attempts = min(x.Attempts+1, 6)
			delay := min(30<<(x.Attempts-1), 600)
			x.RetryAt = now().Add(time.Duration(delay) * time.Second).Unix()
		}
		// Persist after each attempted mutation. If interrupted before this
		// checkpoint, the existing conditional/idempotent replay still applies.
		if err := p.save(o.DataDir); err != nil {
			return err
		}
	}
	locked := 0
	var next int64
	for _, x := range p.Entries {
		if x.Done {
			continue
		}
		locked++
		if next == 0 || x.RetryAt < next {
			next = x.RetryAt
		}
	}
	if locked > 0 {
		msg := fmt.Sprintf("WebDAV file-locked: %d mutation(s) pending; next retry at %s; journal retained", locked, time.Unix(next, 0).UTC().Format(time.RFC3339))
		if firstLock != nil {
			return fmt.Errorf("%s: %w", msg, firstLock)
		}
		return errors.New(msg)
	}
	return nil
}
