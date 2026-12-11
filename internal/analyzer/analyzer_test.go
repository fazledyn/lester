package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

func mk(t *testing.T, root, rel string, size int) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func child(n *Node, name string) *Node {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func setup(t *testing.T) string {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	mk(t, root, "big/a.bin", 300_000)
	mk(t, root, "big/sub/b.bin", 200_000)
	mk(t, root, "small/c.txt", 1_000)
	mk(t, root, "proj/node_modules/x/index.js", 50_000)
	mk(t, root, "top.dat", 100_000)
	mk(t, root, "outside/huge.bin", 5_000_000)
	return root
}

func TestScanTotals(t *testing.T) {
	root := setup(t)
	res, err := Scan(context.Background(), root, Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	r := res.Root
	if r.Files != 6 || r.Apparent != 5_651_000 {
		t.Fatalf("root totals files=%d apparent=%d", r.Files, r.Apparent)
	}
	if r.Children[0].Name != "outside" {
		t.Errorf("children not sorted by size: first is %s", r.Children[0].Name)
	}
	big := child(r, "big")
	if big == nil || big.Apparent != 500_000 || big.Files != 2 || child(big, "sub") == nil {
		t.Fatalf("big: %+v", big)
	}
	if got := child(big, "sub").Path(); got != filepath.Join(root, "big", "sub") {
		t.Errorf("Path() = %s", got)
	}
	nm := child(child(r, "proj"), "node_modules")
	if !nm.Folded || nm.Children != nil || nm.Apparent != 50_000 {
		t.Errorf("node_modules should be folded but sized: %+v", nm)
	}
	if len(res.TopFiles) != 6 || res.TopFiles[0].Path != filepath.Join(root, "outside", "huge.bin") || res.TopFiles[0].Size < res.TopFiles[1].Size {
		t.Errorf("top files: %+v", res.TopFiles)
	}
}

func TestScanLinksAndHardlinks(t *testing.T) {
	root := setup(t)
	scan := filepath.Join(root, "small")
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(scan, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	os.Link(filepath.Join(scan, "c.txt"), filepath.Join(scan, "c-hardlink.txt"))
	res, err := Scan(context.Background(), scan, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l := child(res.Root, "link"); l == nil || !l.Link || l.Children != nil {
		t.Errorf("symlink should be a leaf: %+v", l)
	}
	// Windows exposes no file IDs in directory listings, so a hardlink is
	// counted once per link there (a known limitation); elsewhere it is
	// counted once. Either way the 5 MB behind the symlink is never included.
	limit := int64(1_000 + 512)
	if runtime.GOOS == "windows" {
		limit = 2_000 + 512
	}
	if res.Root.Apparent > limit {
		t.Errorf("followed a link or double-counted a hardlink: apparent=%d", res.Root.Apparent)
	}
}

func TestTopFilesLimit(t *testing.T) {
	root := setup(t)
	res, _ := Scan(context.Background(), root, Options{TopFiles: 2})
	if len(res.TopFiles) != 2 || res.TopFiles[1].Size < 300_000 {
		t.Fatalf("%+v", res.TopFiles)
	}
}

func TestPrune(t *testing.T) {
	res, _ := Scan(context.Background(), setup(t), Options{})
	p := res.Root.Prune(1, 2)
	if len(p.Children) != 2 || p.Children[0].Children != nil {
		t.Fatalf("prune: %d children", len(p.Children))
	}
}

func TestDelete(t *testing.T) {
	root := setup(t)
	res, _ := Scan(context.Background(), root, Options{})
	g := safety.New(platform.Fake(runtime.GOOS, filepath.Dir(root), nil), nil)
	big := child(res.Root, "big")
	before := res.Root.Apparent

	// Dry run: nothing changes.
	Delete(context.Background(), g, res.Root, []*Node{big}, true, nil)
	if _, err := os.Stat(big.Path()); err != nil || res.Root.Apparent != before {
		t.Fatal("dry run changed something")
	}
	if why := Protected(g, res.Root, res.Root); why == "" {
		t.Error("scan root must not be deletable")
	}

	out := Delete(context.Background(), g, res.Root, []*Node{big}, false, nil)
	if out[0].Status != "REMOVED" {
		t.Fatalf("%+v", out[0])
	}
	if _, err := os.Stat(filepath.Join(root, "big")); !os.IsNotExist(err) {
		t.Fatal("not deleted")
	}
	if child(res.Root, "big") != nil || res.Root.Apparent != before-500_000 || res.Root.Files != 4 {
		t.Fatalf("tree not updated: apparent=%d files=%d", res.Root.Apparent, res.Root.Files)
	}
}

func TestScanCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, setup(t), Options{}); err == nil {
		t.Fatal("want context error")
	}
}

func TestDiskUsage(t *testing.T) {
	total, free, err := DiskUsage(t.TempDir())
	if err != nil || total <= 0 || free <= 0 || free > total {
		t.Fatalf("%d %d %v", total, free, err)
	}
}

func TestAdoptUnfolds(t *testing.T) {
	root := setup(t)
	res, _ := Scan(context.Background(), root, Options{})
	nm := child(child(res.Root, "proj"), "node_modules")
	mk(t, root, "proj/node_modules/y/more.js", 10_000) // grew since the scan
	fresh, _ := Scan(context.Background(), nm.Path(), Options{Fold: []string{}})
	before := res.Root.Apparent
	nm.Adopt(fresh.Root)
	if nm.Folded || len(nm.Children) != 2 || child(nm, "x").Parent() != nm {
		t.Fatalf("not unfolded: %+v", nm)
	}
	if res.Root.Apparent != before+10_000 || child(res.Root, "proj").Apparent != 60_000 {
		t.Fatalf("ancestor totals not updated: %d", res.Root.Apparent)
	}
	if got := child(nm, "x").Path(); got != filepath.Join(root, "proj", "node_modules", "x") {
		t.Fatalf("path after adopt: %s", got)
	}
}

// TestRescanDropsStaleNodes: after a rescan, nodes from the old subtree
// must count as gone, and deleting through one must not change the totals
// twice (the reviewer's scenario: rescan D, delete D/sub/b.bin from the
// Large-files list, then delete D/sub).
func TestRescanDropsStaleNodes(t *testing.T) {
	root := setup(t)
	res, _ := Scan(context.Background(), root, Options{})
	big := child(res.Root, "big")
	oldSub := child(big, "sub")
	var oldB *Node
	for _, f := range res.TopFiles {
		if f.Node().Name == "b.bin" {
			oldB = f.Node()
		}
	}
	fresh, _ := Scan(context.Background(), big.Path(), Options{})
	big.Adopt(fresh.Root)
	res.Refresh(fresh, 50)

	if oldSub.Attached(res.Root) || oldB.Attached(res.Root) {
		t.Fatal("nodes from before the rescan still count as attached")
	}
	before := res.Root.Apparent
	oldB.detach() // e.g. deleted via a stale list entry
	if res.Root.Apparent != before {
		t.Fatalf("detaching a stale node changed totals: %d -> %d", before, res.Root.Apparent)
	}
	var newB *Node
	for _, f := range res.TopFiles {
		if f.Node() == oldB {
			t.Fatal("large-files list still has the old node")
		}
		if f.Node().Name == "b.bin" {
			newB = f.Node()
		}
	}
	if newB == nil || !newB.Attached(res.Root) {
		t.Fatal("large-files list lacks the rescanned file")
	}
	newB.detach()
	child(big, "sub").detach()
	if want := before - 200_000; res.Root.Apparent != want {
		t.Fatalf("totals after deletes: %d, want %d", res.Root.Apparent, want)
	}
}
