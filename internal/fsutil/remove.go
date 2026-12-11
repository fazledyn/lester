package fsutil

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/safety"
)

// RemoveOpts tunes SafeRemove.
type RemoveOpts struct {
	DryRun bool
	// OlderThan removes only regular files older than this (directories
	// are removed only if they end up empty). Zero removes everything.
	OlderThan time.Duration
	// KeepTop keeps path itself when it is a directory and removes only its
	// contents (catalog targets with Contents=true).
	KeepTop bool
	Now     time.Time
	Log     *oplog.Log
}

// Result of a SafeRemove call.
type Result struct {
	Path    string   `json:"path"`
	Status  string   `json:"status"` // REMOVED, DRYRUN, SKIPPED, FAILED
	Freed   int64    `json:"freed"`  // on-disk bytes freed (or that would be)
	Files   int64    `json:"files"`
	Skipped int64    `json:"skipped"`          // entries left in place (in use, too new, other device, no permission)
	InUse   int64    `json:"in_use,omitempty"` // of those, files another program had open
	Errors  []string `json:"errors,omitempty"`
}

const maxErrors = 20

// SafeRemove deletes path (confined to allowedRoot) after g approves it.
// It never follows symlinks or reparse points, never crosses devices, and
// keeps going past per-file errors, which are collected in the Result.
func SafeRemove(ctx context.Context, g *safety.Guard, allowedRoot, path string, o RemoveOpts) Result {
	r := Result{Path: path}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if err := g.Validate(path, allowedRoot); err != nil {
		r.Status = string(oplog.Skipped)
		r.Errors = []string{err.Error()}
		o.Log.Record(oplog.Skipped, path, -1, err.Error())
		return r
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		r.Status = string(oplog.Skipped)
		r.Errors = []string{"does not exist"}
		return r
	}
	if err != nil {
		r.Status = string(oplog.Failed)
		r.Errors = []string{err.Error()}
		o.Log.Record(oplog.Failed, path, -1, err.Error())
		return r
	}
	rm := &remover{o: o, r: &r, seen: map[fileID]bool{}}
	rm.rootDev, rm.hasDev = device(fi)
	ctxErr := rm.remove(ctx, path, fi, o.KeepTop)

	switch {
	case o.DryRun:
		r.Status = string(oplog.DryRun)
	case r.Files == 0 && len(r.Errors) > 0:
		r.Status = string(oplog.Failed)
	case r.Files == 0 && r.InUse > 0:
		r.Status = string(oplog.Skipped)
		r.Errors = []string{fmt.Sprintf("%d file(s) in use by another program", r.InUse)}
	case r.Files == 0 && r.Skipped > 0:
		r.Status = string(oplog.Skipped)
	default:
		r.Status = string(oplog.Removed)
	}
	if ctxErr != nil {
		r.Errors = append(r.Errors, "cancelled: "+ctxErr.Error())
	}
	detail := ""
	if r.Skipped > 0 {
		detail = fmt.Sprintf("%d entries kept", r.Skipped)
		if r.InUse > 0 {
			detail += fmt.Sprintf(", %d in use", r.InUse)
		}
	}
	o.Log.Record(oplog.Status(r.Status), path, r.Freed, detail)
	return r
}

type remover struct {
	o       RemoveOpts
	r       *Result
	seen    map[fileID]bool
	rootDev uint64
	hasDev  bool
}

func (m *remover) fail(p string, err error) {
	m.r.Skipped++
	if isInUse(err) {
		m.r.InUse++ // expected (temp files, open caches): counted, not reported one by one
		return
	}
	if len(m.r.Errors) < maxErrors {
		m.r.Errors = append(m.r.Errors, fmt.Sprintf("%s: %v", p, err))
	}
}

// remove deletes p bottom-up. It returns only a cancellation error; per-entry
// problems are recorded in the Result.
func (m *remover) remove(ctx context.Context, p string, fi fs.FileInfo, keep bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if fi.IsDir() && !isLink(fi.Mode()) {
		if m.hasDev {
			if d, ok := device(fi); ok && d != m.rootDev {
				m.r.Skipped++ // mount point of another file system
				return nil
			}
		}
		ents, err := os.ReadDir(p)
		if err != nil {
			m.fail(p, err)
			return nil
		}
		before := m.r.Skipped
		for _, e := range ents {
			cp := filepath.Join(p, e.Name())
			cfi, err := os.Lstat(cp)
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					m.fail(cp, err)
				}
				continue
			}
			if err := m.remove(ctx, cp, cfi, false); err != nil {
				return err
			}
		}
		if keep || m.r.Skipped > before {
			return nil // something inside was kept, or caller keeps the top
		}
		if !m.o.DryRun {
			if err := removeOne(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				m.fail(p, err)
			}
		}
		return nil
	}

	// Sockets, pipes and devices belong to running programs: never removed.
	if fi.Mode()&(fs.ModeSocket|fs.ModeNamedPipe|fs.ModeDevice|fs.ModeCharDevice) != 0 {
		m.r.Skipped++
		return nil
	}
	// File, symlink, junction or other non-directory.
	if m.o.OlderThan > 0 && m.o.Now.Sub(fi.ModTime()) < m.o.OlderThan {
		m.r.Skipped++
		return nil
	}
	var s Size
	count(&s, fi, m.seen)
	if !m.o.DryRun {
		if err := removeOne(p); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				m.fail(p, err)
			}
			return nil
		}
	}
	m.r.Files++
	m.r.Freed += s.OnDisk
	return nil
}
