//go:build unix

package platform

import (
	"os"
	"os/user"
)

func isElevated() bool { return os.Geteuid() == 0 }

func sudoUserHome(name string) string {
	u, err := user.Lookup(name)
	if err != nil {
		return ""
	}
	return u.HomeDir
}
