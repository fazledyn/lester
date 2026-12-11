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
	cmd := exec.Command("sudo", "-p", prompt, "--", exe, HiddenCommand, "--plan", f.Plan, "--result", f.Result)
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
	args = append(args, "--", exe, HiddenCommand, "--plan", f.Plan, "--result", f.Result)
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

// checkOwner: the plan must belong to the user who invoked sudo and be
// private to them.
func checkOwner(path string, fi fs.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot read plan owner")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("plan %s is readable by others", path)
	}
	want := os.Getenv("SUDO_UID")
	if want == "" {
		want = strconv.Itoa(os.Getuid())
	}
	if strconv.FormatUint(uint64(st.Uid), 10) != want {
		return fmt.Errorf("plan %s is not owned by the invoking user", path)
	}
	return nil
}
