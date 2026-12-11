//go:build unix

package elevate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// TerminalCmd returns the sudo command that starts the elevated copy. It
// must run attached to the terminal so sudo can ask for a password (the
// TUI suspends itself around it).
func TerminalCmd(exe string, f Files, count int) *exec.Cmd {
	prompt := fmt.Sprintf("Lester needs administrator rights for %d item(s). Password for %%u: ", count)
	cmd := exec.Command("sudo", "-p", prompt, "--", exe, HiddenCommand, "--dir", f.Dir, "--run", f.RunID)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

// Launch runs the elevated copy through sudo. interactive=false uses
// `sudo -n`, which fails instead of prompting.
func Launch(ctx context.Context, exe string, f Files, interactive bool) error {
	if _, err := exec.LookPath("sudo"); err != nil {
		return errors.New("sudo is not installed; re-run as root with --allow-root")
	}
	args := []string{}
	if !interactive {
		args = append(args, "-n")
	}
	args = append(args, "--", exe, HiddenCommand, "--dir", f.Dir, "--run", f.RunID)
	cmd := exec.CommandContext(ctx, "sudo", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && !interactive {
			return errors.New("sudo needs a password; run in a terminal, or use sudo -v first")
		}
		return fmt.Errorf("sudo: %w", err)
	}
	return nil
}

// invokerUID is the user who ran sudo (or the current user without sudo).
func invokerUID() uint32 {
	if v, err := strconv.ParseUint(os.Getenv("SUDO_UID"), 10, 32); err == nil {
		return uint32(v)
	}
	return uint32(os.Getuid())
}

// checkDirOwner: the state folder must belong to the invoking user and not
// be writable by anyone else, who could otherwise plant files in it.
func checkDirOwner(path string, fi fs.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot read folder owner")
	}
	if st.Uid != invokerUID() {
		return fmt.Errorf("%s is not owned by the invoking user", path)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s is writable by other users", path)
	}
	return nil
}

// checkFile: private to the invoking user, one link only.
func checkFile(_ *os.File, fi fs.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot read file owner")
	}
	if st.Uid != invokerUID() {
		return errors.New("not owned by the invoking user")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return errors.New("readable or writable by other users")
	}
	if st.Nlink != 1 {
		return errors.New("has other hard links")
	}
	return nil
}
