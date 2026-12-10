//go:build unix

package fsutil

import "os"

// removeOne unlinks a single file, link or empty directory.
func removeOne(p string) error { return os.Remove(p) }
