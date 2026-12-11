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
	// Everything below works through directory handles (os.Root), never by
	// re-resolving path names, so a directory swapped for a symlink or
	// junction mid-walk cannot redirect the deletion outside the target.
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		r.Status = string(oplog.Failed)
		r.Errors = []string{err.Error()}
		o.Log.Record(oplog.Failed, path, -1, err.Error())
		return r
	}
	defer parent.Close()
	name := filepath.Base(path)
	fi, err := parent.Lstat(name)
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
	ctxErr := rm.remove(ctx, parent, name, path, fi, o.KeepTop)

	switch {
	case o.DryRun:
		r.Status = string(oplog.DryRun)
	case r.Files == 0 && rm.failures > 0:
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
	// failures counts real errors; entries kept because they were in use,
	// not ours to delete (permission) or changed under us are only skips.
	failures int64
}

func (m *remover) fail(p string, err error) {
	m.r.Skipped++
	if isInUse(err) {
		m.r.InUse++ // expected (temp files, open caches): counted, not reported one by one
		return
	}
	if !errors.Is(err, fs.ErrPermission) && !errors.Is(err, errChanged) {
		m.failures++
	}
	if len(m.r.Errors) < maxErrors {
		m.r.Errors = append(m.r.Errors, fmt.Sprintf("%s: %v", p, err))
	}
}

// errChanged reports an entry replaced while Lester was working on it.
var errChanged = errors.New("changed while being cleaned (possibly replaced by a link); left alone")

// remove deletes the entry name inside dir (shown to the user as p)
// bottom-up. fi is its Lstat result, taken through dir. It returns only a
// cancellation error; per-entry problems are recorded in the Result.
func (m *remover) remove(ctx context.Context, dir *os.Root, name, p string, fi fs.FileInfo, keep bool) error {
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
		kept, err := m.removeChildren(ctx, dir, name, p, fi)
		if err != nil {
			return err
		}
		if keep || kept {
			return nil // something inside was kept, or caller keeps the top
		}
		// With an age limit, a directory must itself be old: a fresh empty
		// one usually belongs to a program that is about to use it.
		if m.o.OlderThan > 0 && m.o.Now.Sub(fi.ModTime()) < m.o.OlderThan {
			m.r.Skipped++
			return nil
		}
		if !m.o.DryRun {
			if err := removeIn(dir, name, fi); err != nil && !errors.Is(err, fs.ErrNotExist) {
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
		if err := removeIn(dir, name, fi); err != nil {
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

// removeChildren opens directory name inside dir, checks it is still the
// directory that was examined, and removes its contents. It reports whether
// anything was kept.
func (m *remover) removeChildren(ctx context.Context, dir *os.Root, name, p string, fi fs.FileInfo) (kept bool, err error) {
	before := m.r.Skipped
	sub, err := dir.OpenRoot(name)
	if err != nil {
		m.fail(p, err)
		return true, nil
	}
	defer sub.Close() // closed before the parent removes it (see below)
	if now, err := sub.Stat("."); err != nil || !os.SameFile(now, fi) {
		m.fail(p, errChanged)
		return true, nil
	}
	f, err := sub.Open(".")
	if err != nil {
		m.fail(p, err)
		return true, nil
	}
	ents, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		m.fail(p, err)
		return true, nil
	}
	for _, e := range ents {
		cp := filepath.Join(p, e.Name())
		cfi, err := sub.Lstat(e.Name())
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				m.fail(cp, err)
			}
			continue
		}
		if err := m.remove(ctx, sub, e.Name(), cp, cfi, false); err != nil {
			return true, err
		}
	}
	sub.Close() // Windows cannot remove a directory with an open handle
	return m.r.Skipped > before, nil
}
