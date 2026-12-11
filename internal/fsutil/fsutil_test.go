package fsutil

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

type tree struct {
	t    *testing.T
	home string
}

func newTree(t *testing.T) *tree {
	h, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &tree{t, h}
}

func (tr *tree) p(rel string) string { return filepath.Join(tr.home, filepath.FromSlash(rel)) }

func (tr *tree) file(rel string, size int, age time.Duration) string {
	p := tr.p(rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		tr.t.Fatal(err)
	}
	if age > 0 {
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
	}
	return p
}

func (tr *tree) guard() *safety.Guard {
	return safety.New(platform.Fake(runtime.GOOS, tr.home, nil), nil)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestDirSize(t *testing.T) {
	tr := newTree(t)
	tr.file("c/a", 1000, 0)
	tr.file("c/sub/b", 3000, 0)
	tr.file("outside/big", 1<<20, 0)
	if err := os.Symlink(tr.p("outside"), tr.p("c/link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	os.Link(tr.p("c/a"), tr.p("c/sub/a-hardlink"))

	s, err := DirSize(context.Background(), tr.p("c"), SizeOpts{})
	if err != nil {
		t.Fatal(err)
	}
	// a + b + the symlink itself; the hardlink is counted once (per link on
	// Windows, which has no cheap file IDs); outside/big never.
	want := int64(4000)
	if runtime.GOOS == "windows" {
		want = 5000
	}
	if s.Apparent < want || s.Apparent > want+256 || s.Dirs != 2 {
		t.Fatalf("size %+v", s)
	}
	if s, _ := DirSize(context.Background(), tr.p("missing"), SizeOpts{}); s.Files != 0 {
		t.Fatal("missing path should be empty")
	}
}

func TestDirSizeOlderThan(t *testing.T) {
	tr := newTree(t)
	tr.file("logs/old", 500, 48*time.Hour)
	tr.file("logs/new", 700, 0)
	s, _ := DirSize(context.Background(), tr.p("logs"), SizeOpts{OlderThan: 24 * time.Hour})
	if s.Apparent != 500 || s.Files != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestSafeRemoveContents(t *testing.T) {
	tr := newTree(t)
	tr.file("cache/x/1", 100, 0)
	tr.file("cache/x/deep/2", 100, 0)
	tr.file("cache/y", 100, 0)
	l, _ := oplog.Open(t.TempDir(), "test", "run1")

	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("cache"), RemoveOpts{KeepTop: true, Log: l})
	if r.Status != "REMOVED" || r.Files != 3 || len(r.Errors) != 0 {
		t.Fatalf("%+v", r)
	}
	if !exists(tr.p("cache")) || exists(tr.p("cache/x")) || exists(tr.p("cache/y")) {
		t.Fatal("KeepTop should keep only the top directory")
	}
	b, _ := os.ReadFile(l.Path())
	if !strings.Contains(string(b), "run=run1 test REMOVED "+tr.p("cache")) {
		t.Fatalf("oplog: %s", b)
	}
}

func TestSafeRemoveDryRun(t *testing.T) {
	tr := newTree(t)
	f := tr.file("cache/a", 4096, 0)
	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("cache"), RemoveOpts{DryRun: true})
	if r.Status != "DRYRUN" || r.Files != 1 || r.Freed == 0 || !exists(f) {
		t.Fatalf("%+v exists=%v", r, exists(f))
	}
}

func TestSafeRemoveNeverFollowsLinks(t *testing.T) {
	tr := newTree(t)
	keep := tr.file("precious/data", 100, 0)
	tr.file("cache/a", 100, 0)
	if err := os.Symlink(tr.p("precious"), tr.p("cache/link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	r := SafeRemove(context.Background(), tr.guard(), tr.p("cache"), tr.p("cache/link"), RemoveOpts{})
	if r.Status != "REMOVED" || exists(tr.p("cache/link")) || !exists(keep) {
		t.Fatalf("link removal: %+v", r)
	}
	os.Symlink(tr.p("precious"), tr.p("cache/link2"))
	SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("cache"), RemoveOpts{})
	if !exists(keep) {
		t.Fatal("followed a symlink while removing a tree")
	}
}

func TestSafeRemoveOlderThan(t *testing.T) {
	tr := newTree(t)
	old := tr.file("tmp/old/f", 10, 72*time.Hour)
	young := tr.file("tmp/new/f", 10, 0)
	ago := time.Now().Add(-72 * time.Hour)
	os.Chtimes(tr.p("tmp/old"), ago, ago)
	os.MkdirAll(tr.p("tmp/fresh-empty"), 0o755) // just created by some program
	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("tmp"), RemoveOpts{KeepTop: true, OlderThan: 24 * time.Hour})
	if exists(old) || exists(tr.p("tmp/old")) || !exists(young) || !exists(tr.p("tmp/fresh-empty")) || r.Skipped != 2 {
		t.Fatalf("%+v", r)
	}
}

// TestSwappedDirectory simulates the race where a directory is replaced by
// a link to somewhere else after it was examined: the walk must notice and
// leave the link target alone.
func TestSwappedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlink privileges")
	}
	tr := newTree(t)
	victim := tr.file("outside/secret", 10, 0)
	tr.file("cache/d/f", 10, 0)
	parent, err := os.OpenRoot(tr.p("cache"))
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	fi, _ := parent.Lstat("d") // examined while still a directory...
	os.RemoveAll(tr.p("cache/d"))
	if err := os.Symlink(tr.p("outside"), tr.p("cache/d")); err != nil { // ...then swapped
		t.Fatal(err)
	}
	r := Result{}
	m := &remover{o: RemoveOpts{Now: time.Now()}, r: &r, seen: map[fileID]bool{}}
	m.remove(context.Background(), parent, "d", tr.p("cache/d"), fi, false)
	if !exists(victim) {
		t.Fatal("followed the swapped-in link and deleted outside the target")
	}
	if r.Skipped == 0 || len(r.Errors) == 0 {
		t.Fatalf("swap not reported: %+v", r)
	}

	// A link to another directory inside the same parent passes os.Root's
	// containment, so the identity check must catch it.
	keep := tr.file("cache/other/f", 10, 0)
	os.Remove(tr.p("cache/d"))
	os.Symlink("other", tr.p("cache/d"))
	r = Result{}
	m = &remover{o: RemoveOpts{Now: time.Now()}, r: &r, seen: map[fileID]bool{}}
	m.remove(context.Background(), parent, "d", tr.p("cache/d"), fi, false)
	if !exists(keep) || len(r.Errors) == 0 || !strings.Contains(r.Errors[0], "changed while being cleaned") {
		t.Fatalf("in-root swap not caught: %+v", r)
	}
}

func TestSafeRemoveRefused(t *testing.T) {
	tr := newTree(t)
	os.MkdirAll(tr.p(".ssh"), 0o700)
	key := tr.file(".ssh/id", 10, 0)
	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p(".ssh"), RemoveOpts{})
	if r.Status != "SKIPPED" || !exists(key) {
		t.Fatalf("%+v", r)
	}
}

func TestSafeRemoveKeepsUnwritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission semantics")
	}
	tr := newTree(t)
	locked := tr.file("cache/locked/f", 10, 0)
	tr.file("cache/free", 10, 0)
	os.Chmod(tr.p("cache/locked"), 0o500)
	defer os.Chmod(tr.p("cache/locked"), 0o755)
	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("cache"), RemoveOpts{KeepTop: true})
	if r.Status != "REMOVED" || r.Files != 1 || r.Skipped == 0 || !exists(locked) || exists(tr.p("cache/free")) {
		t.Fatalf("%+v", r)
	}
}

func TestSafeRemoveCancel(t *testing.T) {
	tr := newTree(t)
	tr.file("cache/a", 10, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := SafeRemove(ctx, tr.guard(), tr.home, tr.p("cache"), RemoveOpts{})
	if !exists(tr.p("cache/a")) || len(r.Errors) == 0 {
		t.Fatalf("%+v", r)
	}
}

func TestSafeRemoveKeepsSockets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix sockets")
	}
	tr := newTree(t)
	os.MkdirAll(tr.p("tmp"), 0o755)
	// Socket paths are limited to ~104 bytes; use a short relative name.
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(tr.p("tmp"))
	l, err := net.Listen("unix", "s.sock")
	if err != nil {
		t.Skip("cannot create socket:", err)
	}
	defer l.Close()
	SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("tmp"), RemoveOpts{KeepTop: true})
	if !exists(tr.p("tmp/s.sock")) {
		t.Fatal("removed a socket")
	}
}

// TestPermissionOnlyIsSkipped: when everything left in place was simply not
// ours to delete, the result is SKIPPED, not FAILED.
func TestPermissionOnlyIsSkipped(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission semantics")
	}
	tr := newTree(t)
	locked := tr.file("cache/locked/f", 10, 0)
	os.Chmod(tr.p("cache/locked"), 0o500)
	defer os.Chmod(tr.p("cache/locked"), 0o755)
	r := SafeRemove(context.Background(), tr.guard(), tr.home, tr.p("cache"), RemoveOpts{KeepTop: true})
	if r.Status != "SKIPPED" || !exists(locked) || len(r.Errors) == 0 {
		t.Fatalf("%+v", r)
	}
}
