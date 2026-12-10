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
		{"%LOCALAPPDATA%/npm-cache", "/la/npm-cache", true},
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
