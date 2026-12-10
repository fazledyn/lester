//go:build unix

package safety

import (
	"os"
	"path/filepath"
	"syscall"
)

// isMountPoint reports whether p is on a different device from its parent.
func isMountPoint(p string) bool {
	a, err := os.Lstat(p)
	if err != nil || !a.IsDir() {
		return false
	}
	b, err := os.Lstat(filepath.Dir(p))
	if err != nil {
		return false
	}
	as, ok1 := a.Sys().(*syscall.Stat_t)
	bs, ok2 := b.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && as.Dev != bs.Dev
}
