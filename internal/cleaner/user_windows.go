package cleaner

import "os/exec"

// Windows has no sudo: an elevated Lester already runs as the same user.
func underSudo() bool { return false }

func dropToInvokingUser(*exec.Cmd) error { return nil }
