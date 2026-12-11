package platform

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestExpand(t *testing.T) {
	home := filepath.FromSlash("/home/u")
	i := Fake("linux", home, map[string]string{"LOCALAPPDATA": "/la", "GOCACHE": "/gc"})
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"~/.npm", "/home/u/.npm", true},
		{"$XDG_CACHE_HOME/pip", "/home/u/.cache/pip", true},
		{"${GOCACHE}", "/gc", true},
		{"%LOCALAPPDATA%/npm-cache", "%LOCALAPPDATA%/npm-cache", true}, // Windows-only syntax
		{"$NOPE/x", "/x", false},
	}
	for _, c := range cases {
		got, ok := i.Expand(c.in)
		if got != filepath.FromSlash(c.want) || ok != c.ok {
			t.Errorf("Expand(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestDirs(t *testing.T) {
	i := Fake("linux", "/home/u", nil)
	if d := i.Dirs(); d.Config != filepath.FromSlash("/home/u/.config/lester") || d.State != filepath.FromSlash("/home/u/.local/state/lester") {
		t.Fatalf("linux dirs: %+v", d)
	}
	i = Fake("darwin", "/Users/u", nil)
	if d := i.Dirs(); d.State != filepath.FromSlash("/Users/u/Library/Logs/lester") {
		t.Fatalf("darwin dirs: %+v", d)
	}
}

func TestDetect(t *testing.T) {
	i := Detect()
	if i.OS != runtime.GOOS || i.Home == "" {
		t.Fatalf("Detect: %+v", i)
	}
}

func TestIsWindowsDrive(t *testing.T) {
	i := Fake("linux", "/home/u", nil)
	i.IsWSL = true
	for p, want := range map[string]bool{"/mnt/c": true, "/mnt/c/Users/x": true, "/mnt/D/": true, "/mnt/wsl": false, "/mnt/cdrom": false, "/home/u": false} {
		if got := i.IsWindowsDrive(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
	i.IsWSL = false
	if i.IsWindowsDrive("/mnt/c") {
		t.Error("not WSL")
	}
}

func TestExpandPercent(t *testing.T) {
	w := Fake("windows", `C:\Users\u`, map[string]string{"A": "%A%x", "LOCALAPPDATA": `C:\Users\u\AppData\Local`})
	if got, ok := w.Expand("%A%"); !ok || got != "%A%x" {
		t.Errorf("self-referencing value: %q %v", got, ok) // must not loop or re-expand
	}
	if got, _ := w.Expand("%LOCALAPPDATA%/Temp"); got != filepath.Clean(`C:\Users\u\AppData\Local/Temp`) {
		t.Errorf("windows: %q", got)
	}
	l := Fake("linux", "/home/u", map[string]string{"PATH": "/bin"})
	if got, ok := l.Expand("/data/50%PATH%off"); !ok || got != filepath.FromSlash("/data/50%PATH%off") {
		t.Errorf("%%VAR%% must stay literal outside Windows: %q", got)
	}
}

func TestExpandHome(t *testing.T) {
	l := Fake("linux", "/home/u", map[string]string{"X": "nope"})
	for in, want := range map[string]string{"~": "/home/u", "~/a": "/home/u/a", "/x/$X": "/x/$X", "/x/~y": "/x/~y", `~\a`: `~\a`} {
		if got := l.ExpandHome(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
