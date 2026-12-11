package platform

import (
	"errors"
	"os/exec"
	"path/filepath"
)

// Reveal shows path in the system file manager: selected in Finder or
// Explorer, or its folder opened on Linux. It does not wait for the app.
func (i *Info) Reveal(path string, isDir bool) error {
	var cmd *exec.Cmd
	switch {
	case i.OS == "darwin":
		cmd = exec.Command("open", "-R", path)
	case i.OS == "windows":
		cmd = exec.Command("explorer.exe", "/select,"+path)
	default:
		dir := path
		if !isDir {
			dir = filepath.Dir(path)
		}
		switch {
		case i.IsWSL && i.Has("wslview"):
			cmd = exec.Command("wslview", dir)
		case i.IsWSL && i.Has("explorer.exe"):
			cmd = exec.Command("explorer.exe", ".")
			cmd.Dir = dir
		case i.Has("xdg-open"):
			cmd = exec.Command("xdg-open", dir)
		default:
			return errors.New("no file manager opener found (install xdg-utils, or wslu on WSL)")
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() //nolint:errcheck // reap the child; explorer.exe often exits non-zero
	return nil
}
