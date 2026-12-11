// Package analyzer measures a directory tree for the disk-usage explorer
// (PLAN.md §10). It never follows symlinks or junctions and, by default,
// never crosses into another file system.
package analyzer

import (
	"path/filepath"
	"sort"
	"time"
)

// Node is a file or directory in the scanned tree.
type Node struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`     // bytes on disk, including children
	Apparent int64     `json:"apparent"` // sum of file lengths
	Files    int64     `json:"files"`    // files at or below this node
	IsDir    bool      `json:"dir"`
	Link     bool      `json:"link,omitempty"`     // symlink/junction: never followed
	Folded   bool      `json:"folded,omitempty"`   // heavy dir (node_modules, .git...): sized, children not kept
	OtherFS  bool      `json:"other_fs,omitempty"` // mount point of another file system: not scanned
	Errors   int64     `json:"unreadable,omitempty"`
	ModTime  time.Time `json:"modified"`
	Children []*Node   `json:"children,omitempty"`
	parent   *Node
}

// Parent returns the containing directory node (nil for the root).
func (n *Node) Parent() *Node { return n.parent }

// Path returns the node's full path.
func (n *Node) Path() string {
	if n.parent == nil {
		return n.Name
	}
	return filepath.Join(n.parent.Path(), n.Name)
}

// SortBy orders children.
type SortBy int

const (
	BySize SortBy = iota
	ByName
	ByModified
)

// Sort orders n's children (not recursively).
func (n *Node) Sort(by SortBy) {
	c := n.Children
	sort.SliceStable(c, func(i, j int) bool {
		switch by {
		case ByName:
			return c[i].Name < c[j].Name
		case ByModified:
			return c[i].ModTime.After(c[j].ModTime)
		}
		if c[i].Size != c[j].Size {
			return c[i].Size > c[j].Size
		}
		return c[i].Name < c[j].Name
	})
}

// detach removes n from its parent and subtracts its totals from every
// ancestor, after n has been deleted from disk.
func (n *Node) detach() {
	p := n.parent
	if p == nil {
		return
	}
	n.parent = nil
	found := false
	for i, c := range p.Children {
		if c == n {
			p.Children = append(p.Children[:i], p.Children[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		return // no longer part of the tree: its size is not in the totals
	}
	for a := p; a != nil; a = a.parent {
		a.Size -= n.Size
		a.Apparent -= n.Apparent
		a.Files -= n.Files
	}
}

// Prune returns a copy of the tree limited to depth levels below n and the
// top largest children per directory, for JSON output.
func (n *Node) Prune(depth, top int) *Node {
	cp := *n
	cp.parent = nil
	cp.Children = nil
	if depth <= 0 {
		return &cp
	}
	for i, c := range n.Children {
		if top > 0 && i >= top {
			break
		}
		cp.Children = append(cp.Children, c.Prune(depth-1, top))
	}
	return &cp
}

// Adopt replaces n's contents with a fresh scan of the same directory
// (unfolding a folded directory, or rescanning), and corrects the totals of
// every ancestor by the difference.
func (n *Node) Adopt(fresh *Node) {
	dSize, dApp, dFiles := fresh.Size-n.Size, fresh.Apparent-n.Apparent, fresh.Files-n.Files
	n.Size, n.Apparent, n.Files, n.Errors = fresh.Size, fresh.Apparent, fresh.Files, fresh.Errors
	n.ModTime = fresh.ModTime
	n.Folded = false
	for _, c := range n.Children {
		c.parent = nil // the old subtree is no longer part of the tree
	}
	n.Children = fresh.Children
	for _, c := range n.Children {
		c.parent = n
	}
	for a := n.parent; a != nil; a = a.parent {
		a.Size += dSize
		a.Apparent += dApp
		a.Files += dFiles
	}
}
