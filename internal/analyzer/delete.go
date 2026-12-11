package analyzer

import (
	"context"

	"github.com/fazledyn/lester/internal/fsutil"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/safety"
)

// Delete removes marked nodes from disk and updates the tree's totals.
// Protected or whitelisted paths are refused by the safety engine and stay
// in the tree. Use RemoveFromDisk + Detach to keep the tree mutation on one
// goroutine (as the TUI does).
func Delete(ctx context.Context, g *safety.Guard, root *Node, marked []*Node, dryRun bool, log *oplog.Log) []fsutil.Result {
	res := RemoveFromDisk(ctx, g, root.Path(), Paths(marked), dryRun, log)
	if !dryRun {
		Detach(marked, res)
	}
	return res
}

// Paths returns the nodes' full paths.
func Paths(nodes []*Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Path()
	}
	return out
}

// RemoveFromDisk deletes paths through fsutil.SafeRemove, confined to
// root. It does not touch the tree, so it is safe to run in the background.
func RemoveFromDisk(ctx context.Context, g *safety.Guard, root string, paths []string, dryRun bool, log *oplog.Log) []fsutil.Result {
	var out []fsutil.Result
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		out = append(out, fsutil.SafeRemove(ctx, g, root, p, fsutil.RemoveOpts{DryRun: dryRun, Log: log}))
	}
	return out
}

// Detach removes fully deleted nodes from the tree (results in the same
// order as nodes, as returned by RemoveFromDisk).
func Detach(nodes []*Node, results []fsutil.Result) {
	for i, r := range results {
		if i < len(nodes) && r.Status == string(oplog.Removed) && r.Skipped == 0 {
			nodes[i].detach()
		}
	}
}

// Attached reports whether n is still part of a tree (not deleted).
func (n *Node) Attached(root *Node) bool {
	for a := n; a != nil; a = a.parent {
		if a == root {
			return true
		}
	}
	return false
}

// Protected reports why a node cannot be deleted, or "" if it can.
func Protected(g *safety.Guard, root, n *Node) string {
	if n == root {
		return "the scan root itself"
	}
	if err := g.Validate(n.Path(), root.Path()); err != nil {
		return err.Error()
	}
	return ""
}
