package safety

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fazledyn/lester/internal/platform"
)

// fakeHome makes a resolved temp home with some structure.
func fakeHome(t *testing.T) (string, *platform.Info) {
	t.Helper()
	h, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".cache/pip/http", ".ssh", "Documents/old", "outside", "cache/keep/me", "cache/junk"} {
		os.MkdirAll(filepath.Join(h, filepath.FromSlash(d)), 0o755)
	}
	return h, platform.Fake(runtime.GOOS, h, map[string]string{})
}

func mustRefuse(t *testing.T, err error, msg string) {
	t.Helper()
	if !errors.Is(err, ErrRefused) {
		t.Errorf("%s: want refusal, got %v", msg, err)
	}
}

func TestValidateBasics(t *testing.T) {
	h, info := fakeHome(t)
	g := New(info, nil)
	cache := filepath.Join(h, ".cache")
	p := func(s string) string { return filepath.Join(h, filepath.FromSlash(s)) }

	if err := g.Validate(p(".cache/pip"), cache); err != nil {
		t.Errorf("normal cache dir: %v", err)
	}
	if err := g.Validate(p(".cache/pip/http"), cache); err != nil {
		t.Errorf("nested cache dir: %v", err)
	}
	if err := g.Validate(p(".cache/missing-is-fine"), cache); err != nil {
		t.Errorf("missing leaf should validate (remove handles ENOENT): %v", err)
	}
	mustRefuse(t, g.Validate("", cache), "empty")
	mustRefuse(t, g.Validate("relative/x", cache), "relative")
	mustRefuse(t, g.Validate(cache+string(filepath.Separator)+".."+string(filepath.Separator)+"x", cache), "dotdot")
	mustRefuse(t, g.Validate(p(".cache/a\nb"), cache), "control char")
	mustRefuse(t, g.Validate(cache, cache), "the root itself")
	mustRefuse(t, g.Validate(p("outside"), cache), "outside root")
	mustRefuse(t, g.Validate(h, filepath.Dir(h)), "home itself")
	mustRefuse(t, g.Validate(p(".ssh"), h), "ssh")
	mustRefuse(t, g.Validate(p(".ssh/id_ed25519"), h), "ssh key")
	mustRefuse(t, g.Validate(p("Documents"), h), "Documents folder itself")
	if err := g.Validate(p("Documents/old"), p("Documents")); err != nil {
		t.Errorf("explicitly marked Documents content: %v", err)
	}
	mustRefuse(t, g.Validate(p(".cache/x/y"), cache), "parent does not exist")
}

func TestValidateSymlinks(t *testing.T) {
	h, info := fakeHome(t)
	g := New(info, nil)
	cache := filepath.Join(h, ".cache")
	// .cache/evil -> ~/outside : deleting .cache/evil/x would delete outside/x.
	if err := os.Symlink(filepath.Join(h, "outside"), filepath.Join(cache, "evil")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	mustRefuse(t, g.Validate(filepath.Join(cache, "evil", "x"), cache), "symlinked parent escapes")
	// The link itself is fine to remove: it is removed as a link.
	if err := g.Validate(filepath.Join(cache, "evil"), cache); err != nil {
		t.Errorf("symlink leaf: %v", err)
	}
	// A symlinked allowed root is resolved too.
	os.Symlink(cache, filepath.Join(h, "cachelink"))
	if err := g.Validate(filepath.Join(h, "cachelink", "pip"), filepath.Join(h, "cachelink")); err != nil {
		t.Errorf("symlinked root: %v", err)
	}
}

func TestDenyLists(t *testing.T) {
	_, info := fakeHome(t)
	g := New(info, nil)
	var denied, allowed []string
	switch runtime.GOOS {
	case "darwin":
		denied = []string{"/System/Library/x", "/usr/bin/ls", "/etc/hosts", "/private/var/db/x", "/Applications", "/Library", "/Users"}
		allowed = []string{"/usr/local/Cellar/x", "/private/var/db/diagnostics/x", "/Library/Caches/x"}
	case "linux":
		denied = []string{"/usr/bin/ls", "/etc/passwd", "/boot/vmlinuz", "/var/lib/dpkg", "/home", "/tmp"}
		allowed = []string{"/var/lib/systemd/coredump/core.1", "/var/cache/apt/archives/x.deb", "/tmp/x"}
	case "windows":
		denied = []string{`C:\Windows\System32\x`, `C:\Program Files\x`, `C:\Windows`, `C:\`}
		allowed = []string{`C:\Windows\Temp\x`, `C:\Windows\SoftwareDistribution\Download\x`}
	}
	for _, p := range denied {
		mustRefuse(t, g.checkLexical(p), p)
	}
	for _, p := range allowed {
		if err := g.checkLexical(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if runtime.GOOS != "linux" {
		mustRefuse(t, g.checkLexical(strings.ToUpper(denied[0])), "case-folded deny")
	}
}

func TestWSLDeniesWindowsDrives(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux rules")
	}
	info := platform.Fake("linux", "/home/u", nil)
	info.IsWSL = true
	err := New(info, nil).checkLexical("/mnt/c/Users/u/AppData/Local/Temp/x")
	mustRefuse(t, err, "/mnt/c")
	if err == nil || !strings.Contains(err.Error(), "lester.exe") {
		t.Errorf("want a WSL-specific reason, got %v", err)
	}
}

func TestWhitelist(t *testing.T) {
	h, info := fakeHome(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, WhitelistFile), []byte(
		"# comment\n\n~/cache/keep\n~/.cache/**/http\n"), 0o644)
	wl, err := LoadWhitelist(info, dir)
	if err != nil {
		t.Fatal(err)
	}
	g := New(info, wl)
	root := filepath.Join(h, "cache")
	mustRefuse(t, g.Validate(filepath.Join(root, "keep"), root), "exact entry")
	mustRefuse(t, g.Validate(filepath.Join(root, "keep", "me"), root), "below entry")
	if err := g.Validate(filepath.Join(root, "junk"), root); err != nil {
		t.Errorf("non-whitelisted sibling: %v", err)
	}
	c := filepath.Join(h, ".cache")
	mustRefuse(t, g.Validate(filepath.Join(c, "pip", "http"), c), "glob entry")
	mustRefuse(t, g.Validate(filepath.Join(c, "pip"), c), "ancestor of glob match")
}

func TestWhitelistFailsClosed(t *testing.T) {
	_, info := fakeHome(t)
	dir := t.TempDir()
	if wl, err := LoadWhitelist(info, dir); err != nil || len(wl.Patterns) != 0 {
		t.Fatalf("missing file should be empty whitelist: %v", err)
	}
	os.WriteFile(filepath.Join(dir, WhitelistFile), []byte("~/a/[unclosed\n"), 0o644)
	if _, err := LoadWhitelist(info, dir); err == nil {
		t.Fatal("bad pattern must be an error")
	}
	os.WriteFile(filepath.Join(dir, WhitelistFile), []byte("$NOT_SET/x\n"), 0o644)
	if _, err := LoadWhitelist(info, dir); err == nil {
		t.Fatal("unset variable must be an error")
	}
}

// FuzzValidate: whatever suffix is appended to the root, an approved path
// is strictly inside the root after symlink resolution.
func FuzzValidate(f *testing.F) {
	for _, s := range []string{"a", "../x", "a/../../b", "evil/x", "./a", "a//b", "..", "a/..", "\x00", "C:\\x", "/abs"} {
		f.Add(s)
	}
	h, err := filepath.EvalSymlinks(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	root := filepath.Join(h, "root")
	os.MkdirAll(filepath.Join(root, "a", "b"), 0o755)
	os.MkdirAll(filepath.Join(h, "outside"), 0o755)
	os.Symlink(filepath.Join(h, "outside"), filepath.Join(root, "evil"))
	g := New(platform.Fake(runtime.GOOS, h, nil), nil)
	f.Fuzz(func(t *testing.T, suffix string) {
		p := root + string(filepath.Separator) + suffix
		if g.Validate(p, root) != nil {
			return
		}
		rp, err := filepath.EvalSymlinks(filepath.Dir(p))
		if err != nil {
			t.Fatalf("approved %q but parent unresolvable", p)
		}
		full := filepath.Join(rp, filepath.Base(p))
		if !strings.HasPrefix(full, root+string(filepath.Separator)) {
			t.Fatalf("approved %q resolves outside root: %q", p, full)
		}
	})
}

func TestRefusesParentsOfProtected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix-style paths")
	}
	home := "/home/u"
	goos := "linux"
	if runtime.GOOS == "darwin" {
		home, goos = "/Users/u", "darwin"
	}
	g := New(platform.Fake(goos, home, nil), nil)
	g.resolve = func(p string) (string, error) { return p, nil }
	g.mountPoint = func(string) bool { return false }
	for _, p := range []string{home + "/.kube", home + "/.docker", home + "/.azure"} {
		err := g.Validate(p, home)
		mustRefuse(t, err, p)
		if err != nil && !strings.Contains(err.Error(), "contains protected") {
			t.Errorf("%s: unexpected reason %v", p, err)
		}
	}
	// Siblings of protected data stay deletable.
	if err := g.Validate(home+"/.kube/cache", home); err != nil {
		t.Errorf(".kube/cache: %v", err)
	}
	if goos == "darwin" {
		for _, p := range []string{home + "/Library/Application Support", home + "/Library/Group Containers", home + "/Library/Messages/Attachments"} {
			mustRefuse(t, g.Validate(p, home), p)
		}
		if err := g.Validate(home+"/Library/Caches/com.x", home+"/Library/Caches"); err != nil {
			t.Errorf("caches: %v", err)
		}
	}
}
