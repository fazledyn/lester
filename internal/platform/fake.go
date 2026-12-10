package platform

import (
	"errors"
	"os/exec"
)

// Fake builds an Info for tests: a given OS, home and environment, and a
// fixed set of binaries on PATH.
func Fake(goos, home string, env map[string]string, bins ...string) *Info {
	set := map[string]bool{}
	for _, b := range bins {
		set[b] = true
	}
	return &Info{
		OS: goos, Arch: "arm64", Home: home,
		Getenv: func(k string) string { return env[k] },
		LookPath: func(b string) (string, error) {
			if set[b] {
				return "/fake/bin/" + b, nil
			}
			return "", &exec.Error{Name: b, Err: errors.New("not found")}
		},
	}
}
