package vault

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Internal staging namespace, never an actual task directory.
const archivePrefix = "__opentodo_archive__/"

func archivePath(p string) bool { return strings.HasPrefix(p, archivePrefix) }

func (e *engine) mergeArchiveNote(p string, n *noteFile, id string) (bool, error) {
	tn, ns := e.st.TaskNotes, e.tn
	if tn.ArchiveOrigins == nil {
		tn.ArchiveOrigins = map[string]string{}
	}
	if id == "" {
		return archivePath(p) || ns.set.archived(n.f), nil
	}
	old := tn.Notes[id]
	a := e.app.Get("task", id)
	if archivePath(p) || ns.set.archived(n.f) && tn.ArchiveOrigins[id] == "" {
		if tn.ArchiveOrigins[id] == "" {
			if !archivePath(p) {
				dest := archivePrefix + path.Base(p)
				if ns.notes[dest] != nil || ns.plain[dest] {
					return false, fmt.Errorf("archive conflict: destination occupied: %s", dest)
				}
			}
			origin := old
			if origin == "" || archivePath(origin) {
				origin = strings.TrimPrefix(p, archivePrefix)
			}
			tn.ArchiveOrigins[id] = origin
			if a.Live() {
				e.body("task", id)["deleted_at"] = e.nowMS()
				e.rep.Trashed++
				e.rep.event("archived", e.notePath(p), id, "archived task in OpenTodo")
			}
		}
		tn.Notes[id], tn.Archived[id] = p, true
		return true, nil
	}
	if tn.ArchiveOrigins[id] != "" {
		// A file moved back by TaskNotes is a restore, never a new task.
		if a == nil {
			return false, fmt.Errorf("archive conflict: cannot restore a permanently purged task")
		}
		if !a.Live() {
			e.body("task", id)["deleted_at"] = nil
		}
		tn.Notes[id] = p
		delete(tn.Archived, id)
		// Keep the origin until planArchiveNote normalizes the tag.
		return true, nil
	}
	return false, nil
}

func archiveTag(set *TNSettings, f *Front, archived bool) []byte {
	if set.archived(f) == archived {
		return nil
	}
	tags := f.strings("tags")
	tag := set.key("archiveTag")
	var next []string
	for _, t := range tags {
		if !strings.EqualFold(normTag(t), normTag(tag)) {
			next = append(next, t)
		}
	}
	if archived {
		next = append(next, tag)
	}
	return []byte(f.apply([]fmEdit{{name: "tags", lines: fmListLines("tags", next, f.index["tags"])}}, nil))
}

// Plan an archive move against the private snapshot; publication converts the
// paired paths into a conditional DAV MOVE rather than a PUT plus DELETE.
func (e *engine) planArchiveNote(id, p string, dry bool) (bool, error) {
	tn, ns := e.st.TaskNotes, e.tn
	a, n := e.app.Get("task", id), ns.notes[p]
	origin := tn.ArchiveOrigins[id]
	if n == nil {
		return origin != "", nil
	}
	if archivePath(p) && a == nil {
		return true, nil
	} // preserve after permanent purge
	if origin == "" && a.Live() {
		return false, nil
	}
	if tn.ArchiveOrigins == nil {
		tn.ArchiveOrigins = map[string]string{}
	}
	dest := p
	archived := !a.Live()
	if archived {
		if tn.ArchiveBases == nil {
			tn.ArchiveBases = map[string]Row{}
		}
		if tn.ArchiveBases[id] == nil {
			if base := e.base.Get("task", id); base != nil {
				tn.ArchiveBases[id] = base
			} else {
				tn.ArchiveBases[id] = a
			}
		}
		if origin == "" {
			origin = p
		}
		if !archivePath(p) {
			dest = archivePrefix + path.Base(p)
		}
		tn.ArchiveOrigins[id] = origin
		tn.Archived[id] = true
	} else {
		if archivePath(p) {
			dest = origin
		}
		delete(tn.ArchiveOrigins, id)
		delete(tn.Archived, id)
		// Keep the task's pre-archive merge base across the restore. On the
		// next cycle normal three-way comparison detects simultaneous edits
		// rather than treating stale archive content as a fresh edit.
		if base := tn.ArchiveBases[id]; base != nil {
			if e.base["task"] == nil {
				e.base["task"] = map[string]Row{}
			}
			e.base["task"][id] = base
			e.racedTasks[id] = true
		}
		delete(tn.ArchiveBases, id)
	}
	if !fs.ValidPath(dest) || dest == "." || (dest != p && (ns.notes[dest] != nil || ns.plain[dest])) {
		return true, fmt.Errorf("archive conflict: destination exists or original path unknown: %s", dest)
	}
	b := archiveTag(ns.set, n.f, archived)
	if b == nil {
		b = n.raw
	}
	if dest != p || string(b) != string(n.raw) {
		if !archived && archivePath(p) {
			e.bridgeChange("restored", "OpenTodo → TaskNotes", e.bridgeTaskTitle(id), nil)
		}
		e.rep.event("archive-move", e.notePath(dest), id, "archive lifecycle: %s → %s", p, dest)
		e.rep.Files = append(e.rep.Files, e.notePath(dest))
		if !dry {
			if dest != p {
				full := filepath.Join(ns.dir, filepath.FromSlash(dest))
				if _, err := os.Lstat(full); !os.IsNotExist(err) {
					return true, fmt.Errorf("archive conflict: destination occupied: %s", dest)
				}
				if err := writeAtomic(full, b); err != nil {
					return true, err
				}
				if err := os.Remove(filepath.Join(ns.dir, filepath.FromSlash(p))); err != nil {
					return true, err
				}
			} else if err := writeAtomic(filepath.Join(ns.dir, filepath.FromSlash(p)), b); err != nil {
				return true, err
			}
			e.rep.Written++
		}
	}
	tn.Notes[id] = dest
	delete(tn.Hashes, p)
	// On restore allow normal field reconciliation on the next cycle, including
	// any archive-only edits, rather than overwriting unknown properties.
	if archived {
		tn.Hashes[dest] = hashOf(b)
	}
	return true, nil
}
