package analyzer

import (
	"context"

	"github.com/fazledyn/lester/internal/fsutil"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/safety"
)

// Delete removes marked nodes from disk through fsutil.SafeRemove,
// confined to the scan root, and updates the tree's totals. Protected or
// whitelisted paths are refused by the safety engine and stay in the tree.
func Delete(ctx context.Context, g *safety.Guard, root *Node, marked []*Node, dryRun bool, log *oplog.Log) []fsutil.Result {
	var out []fsutil.Result
	rootPath := root.Path()
	for _, n := range marked {
		if ctx.Err() != nil {
			break
		}
		r := fsutil.SafeRemove(ctx, g, rootPath, n.Path(), fsutil.RemoveOpts{DryRun: dryRun, Log: log})
		out = append(out, r)
		if !dryRun && r.Status == string(oplog.Removed) && r.Skipped == 0 {
			n.detach()
		}
	}
	return out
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
