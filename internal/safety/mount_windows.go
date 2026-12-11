package safety

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// isMountPoint reports whether p is the root of a volume (including
// volumes mounted on folders).
func isMountPoint(p string) bool {
	u, err := windows.UTF16PtrFromString(fsutilLongPath(p))
	if err != nil {
		return false
	}
	buf := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumePathName(u, &buf[0], uint32(len(buf))); err != nil {
		return false
	}
	vol := strings.TrimSuffix(windows.UTF16ToString(buf), `\`)
	return strings.EqualFold(filepath.Clean(vol), filepath.Clean(p))
}

// fsutilLongPath mirrors fsutil.LongPath (safety cannot import fsutil).
func fsutilLongPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	return `\\?\` + p
}
