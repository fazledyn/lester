package cleaner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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

func TestElevationBatching(t *testing.T) {
	f := newFixture(t)
	mk := func(id string) *Result {
		tg := catalog.ByID(id)
		return &Result{Target: tg, ID: id, Name: tg.Name, Root: tg.Root, Selected: true, UsesCmd: true, Bytes: 100}
	}
	f.file(".cache/pip/x", 10)
	pip := &Result{Target: catalog.ByID("dev.pip"), ID: "dev.pip", Selected: true}
	pip.Candidates, _ = f.eng.Resolve(pip.Target)
	rs := []*Result{mk("linux.apt"), pip, mk("linux.journal")}

	var calls [][]string
	f.eng.Elevate = func(_ context.Context, ids []string, dry bool) ([]Outcome, error) {
		calls = append(calls, ids)
		var o []Outcome
		for _, id := range ids {
			o = append(o, Outcome{ID: id, Status: "REMOVED", Freed: 7})
		}
		return o, nil
	}
	outs := f.eng.Clean(context.Background(), rs, false, nil)
	if len(calls) != 1 || strings.Join(calls[0], ",") != "linux.apt,linux.journal" {
		t.Fatalf("want one batched elevation, got %v", calls)
	}
	if len(outs) != 3 || outs[0].ID != "linux.apt" || outs[0].Freed != 7 || outs[1].ID != "dev.pip" || outs[1].Status != "REMOVED" || outs[2].ID != "linux.journal" {
		t.Fatalf("outcomes out of order or wrong: %+v", outs)
	}

	// A dry run never elevates.
	calls = nil
	outs = f.eng.Clean(context.Background(), []*Result{mk("linux.apt")}, true, nil)
	if len(calls) != 0 || outs[0].Status != "DRYRUN" || outs[0].Freed != 100 {
		t.Fatalf("dry run: calls=%v outs=%+v", calls, outs)
	}

	// A declined prompt marks the admin items skipped, with the reason.
	f.eng.Elevate = func(context.Context, []string, bool) ([]Outcome, error) {
		return nil, errors.New("administrator access was declined")
	}
	outs = f.eng.Clean(context.Background(), []*Result{mk("linux.apt")}, false, nil)
	if outs[0].Status != "SKIPPED" || !strings.Contains(outs[0].Errors[0], "declined") {
		t.Fatalf("declined: %+v", outs)
	}
}

func TestSettingsApply(t *testing.T) {
	ts := []*catalog.Target{catalog.ByID("linux.journal"), catalog.ByID("linux.tmp")}
	catalog.Settings{LogAgeDays: 3, TmpAgeDays: 30}.Apply(ts)
	if ts[0].Cmd[0][1] != "--vacuum-time=3d" || ts[1].OlderThan != 30*24*time.Hour {
		t.Fatalf("%v %v", ts[0].Cmd, ts[1].OlderThan)
	}
}

// TestFilteredScanKeepsOwnership: narrowing the scan (--only, --category,
// disabled_targets) must not let the "everything else" sweep pick up folders
// that belong to targets left out of it.
func TestFilteredScanKeepsOwnership(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses linux-style catalog paths")
	}
	f := newFixture(t)
	f.file(".cache/pip/http/a", 10000)
	f.file(".cache/huggingface/hub/model.bin", 9000)
	f.file(".cache/someapp/c", 7000)
	f.eng.Claim = catalog.For(f.eng.Info, nil)
	var only []*catalog.Target
	for _, tg := range f.eng.Claim {
		if tg.ID == "linux.user-caches" {
			only = append(only, tg)
		}
	}
	r := find(f.eng.Scan(context.Background(), only, nil), "linux.user-caches")
	var got []string
	for _, c := range r.Candidates {
		got = append(got, filepath.Base(c.Path))
	}
	if len(got) != 1 || got[0] != "someapp" {
		t.Fatalf("sweep took %v; want only someapp", got)
	}
}

// TestNestedTargetsDoNotOverlap: snap Firefox's cache lives inside the snap
// app-cache folder. The broad target must leave it to browser.firefox,
// which checks whether Firefox is running.
func TestNestedTargetsDoNotOverlap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses linux-style catalog paths")
	}
	f := newFixture(t)
	f.file("snap/firefox/common/.cache/mozilla/firefox/p.default/cache2/x", 5000)
	f.file("snap/other/common/.cache/thing/y", 3000)
	f.eng.Claim = catalog.For(f.eng.Info, nil)
	rs := f.eng.Scan(context.Background(), f.eng.Claim, nil)
	snap := find(rs, "linux.snap-app-caches")
	for _, c := range snap.Candidates {
		if strings.Contains(c.Path, "firefox") {
			t.Fatalf("snap-app-caches claimed %s, which belongs to browser.firefox", c.Path)
		}
	}
	if len(snap.Candidates) != 1 {
		t.Fatalf("want the other snap's cache, got %v", snap.Candidates)
	}
	if ff := find(rs, "browser.firefox"); ff == nil || len(ff.Candidates) == 0 || ff.Selected {
		t.Fatalf("firefox should own its cache and stay unselected while running: %+v", ff)
	}
}

// TestWhitelistedOnlyIsSkipped: an item whose only path the user
// whitelisted is SKIPPED (with the reason), not FAILED.
func TestWhitelistedOnlyIsSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses linux-style catalog paths")
	}
	f := newFixture(t)
	f.file(".cache/pip/http/a", 10000)
	wl, err := safety.WhitelistFromPatterns(f.eng.Info, []string{"~/.cache/pip/**"})
	if err != nil {
		t.Fatal(err)
	}
	f.eng.Guard = safety.New(f.eng.Info, wl)
	var pip []*catalog.Target
	for _, tg := range catalog.For(f.eng.Info, nil) {
		if tg.ID == "dev.pip" {
			pip = append(pip, tg)
		}
	}
	rs := f.eng.Scan(context.Background(), pip, nil)
	rs[0].Selected = true
	outs := f.eng.Clean(context.Background(), rs, false, nil)
	if len(outs) != 1 || outs[0].Status != "SKIPPED" || len(outs[0].Errors) == 0 || !f.exists(".cache/pip/http/a") {
		t.Fatalf("%+v", outs)
	}
}

func TestExtremeNeedsConfirmation(t *testing.T) {
	f := newFixture(t)
	var got []catalog.Item
	runs := 0
	tg := &catalog.Target{
		ID: "test.extreme", Category: catalog.Containers, Name: "Extreme thing", Risk: catalog.Extreme,
		Size: func(context.Context, *catalog.Env) (int64, error) { return 1000, nil },
		List: func(context.Context, *catalog.Env) ([]catalog.Item, error) {
			return []catalog.Item{{ID: "c1", Label: "one"}}, nil
		},
		Run: func(_ context.Context, e *catalog.Env) (int64, error) {
			runs++
			got = e.Items
			return 1000, nil
		},
	}
	rs := f.eng.Scan(context.Background(), []*catalog.Target{tg}, nil)
	if len(rs) != 1 || rs[0].Selected || len(rs[0].Items) != 1 {
		t.Fatalf("extreme items must be listed and never preselected: %+v", rs)
	}
	f.eng.Extreme = true
	rs = f.eng.Scan(context.Background(), []*catalog.Target{tg}, nil)
	if !rs[0].Selected {
		t.Fatal("--extreme should preselect extreme items")
	}
	if ext := Extreme(rs); len(ext) != 1 {
		t.Fatalf("Extreme(): %v", ext)
	}

	outs := f.eng.Clean(context.Background(), rs, false, nil)
	if runs != 0 || outs[0].Status != "SKIPPED" {
		t.Fatalf("unconfirmed extreme item ran: %+v", outs)
	}
	f.eng.ExtremeConfirmed = true
	outs = f.eng.Clean(context.Background(), rs, false, nil)
	if runs != 1 || outs[0].Status != "REMOVED" || len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("confirmed run: %+v items=%v", outs, got)
	}

	// Nothing listed: nothing to show, whatever the size estimate says.
	tg.List = func(context.Context, *catalog.Env) ([]catalog.Item, error) { return nil, nil }
	if rs := f.eng.Scan(context.Background(), []*catalog.Target{tg}, nil); len(rs) != 0 {
		t.Fatalf("empty list should hide the item: %+v", rs)
	}
}
