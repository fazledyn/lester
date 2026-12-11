//go:build unix

package cleaner

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

func underSudo() bool { return os.Getenv("SUDO_UID") != "" }

// dropToInvokingUser makes cmd run as SUDO_UID/SUDO_GID with that user's
// HOME, so `sudo lester` never fills root's caches or cleans root's tools.
func dropToInvokingUser(cmd *exec.Cmd) error {
	uid, err1 := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32)
	gid, err2 := strconv.ParseUint(os.Getenv("SUDO_GID"), 10, 32)
	if err1 != nil || err2 != nil {
		return fmt.Errorf("cannot determine the invoking user")
	}
	// Fail closed: without the user's home and groups the command would act
	// on root's files, or lack access the user has (e.g. the docker group).
	u, err := user.LookupId(strconv.FormatUint(uid, 10))
	if err != nil {
		return fmt.Errorf("cannot look up the invoking user: %w", err)
	}
	gids, err := u.GroupIds()
	if err != nil {
		return fmt.Errorf("cannot look up the invoking user's groups: %w", err)
	}
	var groups []uint32
	for _, g := range gids {
		if n, err := strconv.ParseUint(g, 10, 32); err == nil {
			groups = append(groups, uint32(n))
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: groups}}
	cmd.Env = append(cmd.Env, "HOME="+u.HomeDir, "USER="+u.Username, "LOGNAME="+u.Username)
	return nil
}
