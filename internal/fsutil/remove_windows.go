package fsutil

import (
	"io/fs"
	"os"
)

// removeIn deletes the file, link/junction or empty directory name inside
// dir, clearing the read-only attribute first if needed. Files held open by
// another process fail with a sharing violation and are reported as kept.
func removeIn(dir *os.Root, name string, fi fs.FileInfo) error {
	err := dir.Remove(name)
	if err == nil || !os.IsPermission(err) || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o200 != 0 {
		return err
	}
	// Read-only regular file: make it writable, but only if the name still
	// refers to the file examined (Chmod would follow a swapped-in link).
	if now, lerr := dir.Lstat(name); lerr != nil || !os.SameFile(now, fi) {
		return err
	}
	if dir.Chmod(name, 0o666) != nil {
		return err
	}
	return dir.Remove(name)
}
