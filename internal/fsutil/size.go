package fsutil

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Size is the result of measuring a path.
type Size struct {
	Apparent int64 `json:"apparent"` // sum of file lengths
	OnDisk   int64 `json:"on_disk"`  // allocated blocks (Unix); = Apparent on Windows
	Files    int64 `json:"files"`
	Dirs     int64 `json:"dirs"`
	Errors   int64 `json:"errors"` // unreadable entries
}

// Add accumulates s2 into s.
func (s *Size) Add(s2 Size) {
	s.Apparent += s2.Apparent
	s.OnDisk += s2.OnDisk
	s.Files += s2.Files
	s.Dirs += s2.Dirs
	s.Errors += s2.Errors
}

// SizeOpts tunes a measurement.
type SizeOpts struct {
	// OlderThan counts only regular files whose mtime is older than this.
	OlderThan time.Duration
	// Now is the reference time for OlderThan (default time.Now()).
	Now time.Time
	// Seen de-duplicates hardlinks across several calls; optional.
	Seen map[fileID]bool
}

// DirSize measures path without following symlinks or crossing devices.
// A missing path has zero size and no error. Cancelling ctx returns the
// partial size and ctx.Err().
func DirSize(ctx context.Context, path string, o SizeOpts) (Size, error) {
	var s Size
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.Seen == nil {
		o.Seen = map[fileID]bool{}
	}
	root, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	rootDev, hasDev := device(root)
	err = walk(ctx, path, root, func(p string, fi fs.FileInfo) bool {
		if fi.IsDir() {
			if hasDev && p != path {
				if d, ok := device(fi); ok && d != rootDev {
					return false // other file system: don't descend
				}
			}
			s.Dirs++
			return true
		}
		if o.OlderThan > 0 && (fi.Mode().IsRegular() && o.Now.Sub(fi.ModTime()) < o.OlderThan) {
			return true
		}
		count(&s, fi, o.Seen)
		return true
	}, func(string, error) { s.Errors++ })
	return s, err
}

func count(s *Size, fi fs.FileInfo, seen map[fileID]bool) {
	st := sysStat(fi)
	if st.hasID && st.nlink > 1 {
		if seen[st.id] {
			return
		}
		seen[st.id] = true
	}
	s.Files++
	s.Apparent += fi.Size()
	s.OnDisk += st.onDisk
}

// walk visits path and, for directories where visit returns true, its
// children. Links are visited but never followed.
func walk(ctx context.Context, path string, fi fs.FileInfo, visit func(string, fs.FileInfo) bool, onErr func(string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !visit(path, fi) || !fi.IsDir() || isLink(fi.Mode()) {
		return nil
	}
	ents, err := os.ReadDir(path)
	if err != nil {
		onErr(path, err)
	}
	for _, e := range ents {
		cp := filepath.Join(path, e.Name())
		cfi, err := os.Lstat(cp)
		if err != nil {
			onErr(cp, err)
			continue
		}
		if err := walk(ctx, cp, cfi, visit, onErr); err != nil {
			return err
		}
	}
	return nil
}
