//go:build unix

package elevate

import (
	"os"
	"strconv"
)

// ChownToInvoker gives files the elevated copy may have created (log,
// config) back to the user who ran sudo, so later unprivileged runs can
// still write them. Missing paths are ignored.
func ChownToInvoker(paths ...string) {
	uid, err1 := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(os.Getenv("SUDO_GID"))
	if err1 != nil || err2 != nil {
		return
	}
	for _, p := range paths {
		_ = os.Lchown(p, uid, gid)
	}
}
