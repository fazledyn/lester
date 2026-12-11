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
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	if u, err := user.LookupId(strconv.FormatUint(uid, 10)); err == nil {
		cmd.Env = append(cmd.Env, "HOME="+u.HomeDir, "USER="+u.Username, "LOGNAME="+u.Username)
	}
	return nil
}
