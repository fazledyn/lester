//go:build unix

package elevate

import (
	"os"
	"strconv"
)

// Invoker returns the user and group that ran `sudo lester`, when Lester
// runs as root under sudo.
func Invoker() (uid, gid int, ok bool) {
	if os.Geteuid() != 0 {
		return 0, 0, false
	}
	uid, err1 := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(os.Getenv("SUDO_GID"))
	return uid, gid, err1 == nil && err2 == nil && uid != 0
}
