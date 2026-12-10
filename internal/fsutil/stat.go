// Package fsutil measures and removes files. It is the only package that
// deletes anything, and only after safety.Guard approves (PLAN.md §6).
package fsutil

import "io/fs"

// fileID identifies a file for hardlink de-duplication.
type fileID struct{ dev, ino uint64 }

// statInfo is the portable subset of a stat result we need.
type statInfo struct {
	id     fileID
	hasID  bool
	nlink  uint64
	onDisk int64
}

// isLink reports entries that must never be followed: symlinks, and on
// Windows junctions and other reparse points (ModeIrregular).
func isLink(m fs.FileMode) bool {
	return m&fs.ModeSymlink != 0 || m&fs.ModeIrregular != 0
}
