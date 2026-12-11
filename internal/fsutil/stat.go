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

// FileStat is the exported view of a stat result for other packages.
type FileStat struct {
	Dev, Ino uint64
	HasID    bool // Dev/Ino are meaningful (Unix)
	Nlink    uint64
	OnDisk   int64 // allocated bytes (Unix); logical size on Windows
}

// Stat extracts FileStat from an Lstat result.
func Stat(fi fs.FileInfo) FileStat {
	s := sysStat(fi)
	return FileStat{Dev: s.id.dev, Ino: s.id.ino, HasID: s.hasID, Nlink: s.nlink, OnDisk: s.onDisk}
}

// Device returns the file system device of fi (Unix only).
func Device(fi fs.FileInfo) (uint64, bool) { return device(fi) }

// IsLink reports symlinks and Windows reparse points, which are never followed.
func IsLink(m fs.FileMode) bool { return isLink(m) }
