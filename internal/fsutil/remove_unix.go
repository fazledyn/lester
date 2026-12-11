//go:build unix

package fsutil

import (
	"io/fs"
	"os"
)

// removeIn unlinks the file, link or empty directory name inside dir
// (unlinkat on the directory handle: links are removed, never followed).
func removeIn(dir *os.Root, name string, _ fs.FileInfo) error { return dir.Remove(name) }
