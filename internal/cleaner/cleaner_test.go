package cleaner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

type fixture struct {
	home string
	eng  *Engine
	cmds []string
}

func newFixture(t *testing.T, bins ...string) *fixture {
	h, _ := filepath.EvalSymlinks(t.TempDir())
	env := map[string]string{"XDG_CACHE_HOME": filepath.Join(h, ".cache")}
	info := platform.Fake("linux", h, env, bins...)
	f := &fixture{home: h}
	f.eng = &Engine{
		Info: info, Guard: safety.New(info, nil), Timeout: 10e9,
		Exec: func(_ context.Context, argv ...string) (string, error) {
			f.cmds = append(f.cmds, strings.Join(argv, " "))
			return "", nil
		},
		Running: func(context.Context) map[string]bool { return map[string]bool{"firefox": true} },
	}
	return f
}

func (f *fixture) file(rel string, n int) {
	p := filepath.Join(f.home, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, make([]byte, n), 0o644)
}

func (f *fixture) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.home, filepath.FromSlash(rel)))
	return err == nil
}

func find(rs []*Result, id string) *Result {
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func TestScanAndClean(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses linux-style catalog paths")
	}
	f := newFixture(t)
	f.file(".cache/pip/http/a", 10000)
	f.file(".cache/thumbnails/large/b.png", 5000)
	f.file(".cache/someapp/c", 7000)
	f.file(".cache/mozilla/firefox/x.default/cache2/entries/d", 3000)
	f.file(".cache/lester/keep", 100)
	f.file(".m2/repository/org/e.jar", 2000)
	f.file(".ssh/id_ed25519", 100)

	targets := catalog.For(f.eng.Info, nil)
	rs := f.eng.Scan(context.Background(), targets, nil)

	pip, thumbs, generic, ff, maven := find(rs, "dev.pip"), find(rs, "linux.thumbnails"), find(rs, "linux.user-caches"), find(rs, "browser.firefox"), find(rs, "dev.maven")
	if pip == nil || thumbs == nil || generic == nil || ff == nil || maven == nil {
		t.Fatalf("missing results: %v", ids(rs))
	}
	// The generic ~/.cache sweep must not double count pip, thumbnails,
	// firefox or Lester's own cache.
	for _, c := range generic.Candidates {
		b := filepath.Base(c.Path)
		if b != "someapp" {
			t.Errorf("generic sweep claimed %s", c.Path)
		}
	}
	if !pip.Selected || !thumbs.Selected {
		t.Error("safe targets should be preselected")
	}
	if generic.Selected || maven.Selected {
		t.Error("moderate targets must not be preselected without --aggressive")
	}
	if ff.Selected || len(ff.Running) == 0 {
		t.Error("running browser must not be preselected")
	}

	// Dry run changes nothing.
	outs := f.eng.Clean(context.Background(), rs, true, nil)
	if !f.exists(".cache/pip/http/a") || len(outs) != 2 {
		t.Fatalf("dry run: %+v", outs)
	}
	for _, o := range outs {
		if o.Status != "DRYRUN" || o.Freed <= 0 {
			t.Errorf("dry outcome %+v", o)
		}
	}

	outs = f.eng.Clean(context.Background(), rs, false, nil)
	if f.exists(".cache/pip/http") || f.exists(".cache/thumbnails/large") {
		t.Error("selected targets not cleaned")
	}
	if !f.exists(".cache/pip") || !f.exists(".cache/someapp/c") || !f.exists(".m2/repository/org/e.jar") ||
		!f.exists(".cache/lester/keep") || !f.exists(".ssh/id_ed25519") || !f.exists(".cache/mozilla/firefox/x.default/cache2/entries/d") {
		t.Error("cleaned something that was not selected")
	}
	for _, o := range outs {
		if o.Status != "REMOVED" {
			t.Errorf("outcome %+v", o)
		}
	}
}

func TestAggressive(t *testing.T) {
	f := newFixture(t)
	f.file(".m2/repository/org/e.jar", 2000)
	f.eng.Aggressive = true
	rs := f.eng.Scan(context.Background(), catalog.For(f.eng.Info, nil), nil)
	if r := find(rs, "dev.maven"); r == nil || !r.Selected {
		t.Fatal("--aggressive should preselect moderate targets")
	}
}

func TestCommandTargetsAndAdmin(t *testing.T) {
	f := newFixture(t, "npm", "apt-get")
	f.file(".npm/_cacache/index/x", 4000)
	rs := f.eng.Scan(context.Background(), catalog.For(f.eng.Info, nil), nil)
	npm := find(rs, "dev.npm")
	if npm == nil || !npm.UsesCmd || !npm.Selected {
		t.Fatalf("npm: %+v", npm)
	}
	f.eng.Clean(context.Background(), []*Result{npm}, false, nil)
	if len(f.cmds) != 1 || f.cmds[0] != "npm cache clean --force" {
		t.Fatalf("cmds: %v", f.cmds)
	}
	if !f.exists(".npm/_cacache/index/x") {
		t.Fatal("native command target must not delete files itself")
	}

	// Admin targets are skipped, with instructions, when not elevated.
	apt := &Result{Target: catalog.ByID("linux.apt"), ID: "linux.apt", Selected: true, UsesCmd: true}
	outs := f.eng.Clean(context.Background(), []*Result{apt}, false, nil)
	if outs[0].Status != "SKIPPED" || !strings.Contains(outs[0].Errors[0], "sudo lester") {
		t.Fatalf("apt: %+v", outs[0])
	}
}

func ids(rs []*Result) []string {
	var s []string
	for _, r := range rs {
		s = append(s, r.ID)
	}
	return s
}
