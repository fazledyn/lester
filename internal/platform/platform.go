// Package platform detects the operating system Lester runs on and where
// things live on it. Nothing outside this package should branch on
// runtime.GOOS directly; use Info instead.
package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Info describes the machine Lester is running on.
type Info struct {
	OS         string   `json:"os"`   // darwin, linux, windows
	Arch       string   `json:"arch"` // amd64, arm64
	Version    string   `json:"version"`
	IsWSL      bool     `json:"wsl"`
	WSLDistro  string   `json:"wsl_distro,omitempty"`
	Distro     string   `json:"distro,omitempty"`        // os-release ID
	DistroLike string   `json:"distro_family,omitempty"` // debian, fedora, arch, suse, alpine, other
	PkgMgrs    []string `json:"package_managers"`
	Systemd    bool     `json:"systemd,omitempty"` // systemd is PID 1 (linux)
	IsElevated bool     `json:"elevated"`
	CanElevate bool     `json:"can_elevate"`
	Home       string   `json:"home"`

	// Getenv reads environment variables; tests replace it with a fake.
	Getenv func(string) string `json:"-"`
	// LookPath finds binaries; tests replace it with a fake.
	LookPath func(string) (string, error) `json:"-"`
}

// Detect inspects the current machine.
func Detect() *Info {
	i := &Info{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
	}
	i.Home = userHome()
	detectOS(i) // per-OS file
	return i
}

// Has reports whether a binary is available on PATH.
func (i *Info) Has(bin string) bool {
	_, err := i.LookPath(bin)
	return err == nil
}

// Expand replaces a leading "~", $VAR / ${VAR} (Unix style) and %VAR%
// (Windows style) in p, then cleans it. Unknown variables expand to "" and
// the result is returned with ok=false so callers can skip the pattern.
func (i *Info) Expand(p string) (string, bool) {
	ok := true
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		p = i.Home + p[1:]
	}
	look := func(k string) string {
		v := i.env(k)
		if v == "" {
			ok = false
		}
		return v
	}
	// %VAR% (Windows only). Scan forward past each substitution so a value
	// that itself contains %...% is never expanded again (or forever).
	if i.OS == "windows" {
		var b strings.Builder
		rest := p
		for {
			a := strings.Index(rest, "%")
			if a < 0 {
				break
			}
			e := strings.Index(rest[a+1:], "%")
			if e < 0 {
				break
			}
			b.WriteString(rest[:a])
			b.WriteString(look(rest[a+1 : a+1+e]))
			rest = rest[a+2+e:]
		}
		p = b.String() + rest
	}
	p = os.Expand(p, look)
	if p == "" {
		return "", false
	}
	return filepath.Clean(filepath.FromSlash(p)), ok
}

// ExpandHome expands only a leading "~": for paths typed by the user, which
// the shell has already expanded (variables are left alone, so a folder
// named "a$b" or "50%" means exactly that).
func (i *Info) ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || (i.OS == "windows" && strings.HasPrefix(p, `~\`)) {
		return i.Home + p[1:]
	}
	return p
}

// env returns environment variables, with XDG defaults filled in so catalog
// entries can always use $XDG_CACHE_HOME etc.
func (i *Info) env(k string) string {
	if v := i.Getenv(k); v != "" {
		return v
	}
	switch k {
	case "HOME":
		return i.Home
	case "XDG_CACHE_HOME":
		return filepath.Join(i.Home, ".cache")
	case "XDG_CONFIG_HOME":
		return filepath.Join(i.Home, ".config")
	case "XDG_DATA_HOME":
		return filepath.Join(i.Home, ".local", "share")
	case "XDG_STATE_HOME":
		return filepath.Join(i.Home, ".local", "state")
	}
	return ""
}

// Pretty is a one-line description, e.g. "macOS 15.5 · arm64".
func (i *Info) Pretty() string {
	name := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[i.OS]
	if name == "" {
		name = i.OS
	}
	s := name
	if i.Version != "" {
		s = i.Version
		if i.OS == "darwin" {
			s = "macOS " + i.Version
		}
	}
	if i.IsWSL {
		s += " (WSL2)"
	}
	return s + " · " + i.Arch
}

func userHome() string {
	// Under sudo on Unix, act on the invoking user's home, not root's.
	if u := os.Getenv("SUDO_USER"); u != "" && runtime.GOOS != "windows" {
		if h := sudoUserHome(u); h != "" {
			return h
		}
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

// IsWindowsDrive reports a path on a Windows drive mounted inside WSL
// (/mnt/c/...). Lester reads such paths but never deletes from them.
func (i *Info) IsWindowsDrive(path string) bool {
	if !i.IsWSL || !strings.HasPrefix(path, "/mnt/") || len(path) < 6 {
		return false
	}
	c := path[5]
	return ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && (len(path) == 6 || path[6] == '/')
}
