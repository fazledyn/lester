package fsutil

import (
	"os"

	"golang.org/x/sys/windows"
)

// removeOne deletes a single file, link/junction or empty directory,
// clearing the read-only attribute first if needed. Files held open by
// another process fail with a sharing violation and are reported as kept.
func removeOne(p string) error {
	err := os.Remove(p)
	if err == nil || !os.IsPermission(err) {
		return err
	}
	u, convErr := windows.UTF16PtrFromString(LongPath(p))
	if convErr != nil {
		return err
	}
	attrs, aErr := windows.GetFileAttributes(u)
	if aErr != nil || attrs&windows.FILE_ATTRIBUTE_READONLY == 0 {
		return err
	}
	if windows.SetFileAttributes(u, attrs&^windows.FILE_ATTRIBUTE_READONLY) != nil {
		return err
	}
	return os.Remove(p)
}
