package analyzer

import (
	"container/heap"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultFold are heavy directories shown folded (sized, children dropped).
var DefaultFold = []string{"node_modules", ".git", "target", ".venv", "venv", "__pycache__", "DerivedData", "Pods", ".gradle", ".cache"}

// Options tune a scan.
type Options struct {
	Workers     int      // parallel directory readers (default 2×CPU, min 4)
	CrossMounts bool     // descend into other file systems
	Fold        []string // directory names to fold
	TopFiles    int      // how many largest files to keep (default 50)
	// Progress is called about ten times a second while scanning.
	Progress func(Progress)
}

// Progress is a running total.
type Progress struct {
	Files   int64
	Bytes   int64
	Current string
}

// Result of a scan.
type Result struct {
	Root     *Node
	TopFiles []FileEntry
	Elapsed  time.Duration
}

// FileEntry is one of the largest files.
type FileEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	node *Node
}

// Node returns the tree node for the entry.
func (f FileEntry) Node() *Node { return f.node }

// Refresh updates the largest-files list after part of the tree was
// replaced by fresh (see Node.Adopt) or deleted: entries no longer in the
// tree are dropped, and fresh's files are merged in.
func (r *Result) Refresh(fresh *Result, keep int) {
	var out []FileEntry
	seen := map[*Node]bool{}
	add := func(list []FileEntry) {
		for _, f := range list {
			if n := f.node; n != nil && !seen[n] && n.Attached(r.Root) {
				seen[n] = true
				out = append(out, f)
			}
		}
	}
	add(r.TopFiles)
	if fresh != nil {
		add(fresh.TopFiles)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	if keep > 0 && len(out) > keep {
		out = out[:keep]
	}
	r.TopFiles = out
}

type scanner struct {
	opt     Options
	ctx     context.Context
	sem     chan struct{}
	fold    map[string]bool
	rootDev uint64
	hasDev  bool

	mu   sync.Mutex
	seen map[fileID]bool
	top  fileHeap

	files, bytes atomic.Int64
	current      atomic.Value
}

// Scan measures path. Cancelling ctx stops early and returns what was
// measured so far along with ctx.Err().
func Scan(ctx context.Context, path string, opt Options) (*Result, error) {
	start := time.Now()
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if opt.Workers <= 0 {
		opt.Workers = max(4, 2*runtime.NumCPU())
	}
	if opt.TopFiles <= 0 {
		opt.TopFiles = 50
	}
	if opt.Fold == nil {
		opt.Fold = DefaultFold
	}
	s := &scanner{opt: opt, ctx: ctx, sem: make(chan struct{}, opt.Workers), fold: map[string]bool{}, seen: map[fileID]bool{}}
	for _, f := range opt.Fold {
		s.fold[f] = true
	}
	s.rootDev, s.hasDev = device(fi)
	s.current.Store(abs)

	root := &Node{Name: abs, IsDir: fi.IsDir(), ModTime: fi.ModTime()}
	stop := s.reportProgress()
	if root.IsDir {
		s.dir(root, abs, 0)
	} else {
		s.file(root, fi, abs)
	}
	stop()

	res := &Result{Root: root, Elapsed: time.Since(start)}
	for s.top.Len() > 0 {
		res.TopFiles = append(res.TopFiles, heap.Pop(&s.top).(FileEntry))
	}
	for i, j := 0, len(res.TopFiles)-1; i < j; i, j = i+1, j-1 {
		res.TopFiles[i], res.TopFiles[j] = res.TopFiles[j], res.TopFiles[i]
	}
	return res, ctx.Err()
}

func (s *scanner) reportProgress() (stop func()) {
	if s.opt.Progress == nil {
		return func() {}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				s.opt.Progress(Progress{Files: s.files.Load(), Bytes: s.bytes.Load(), Current: s.current.Load().(string)})
			}
		}
	}()
	return func() { close(done); wg.Wait() }
}

// dir fills n with the contents of path. depth limits goroutine fan-out
// to the upper levels, where it pays off.
func (s *scanner) dir(n *Node, path string, depth int) {
	if s.ctx.Err() != nil {
		return
	}
	s.current.Store(path)
	ents, err := os.ReadDir(path)
	if err != nil {
		n.Errors++
	}
	var wg sync.WaitGroup
	n.Children = make([]*Node, 0, len(ents))
	for _, e := range ents {
		fi, err := e.Info() // lstat: links are not followed
		if err != nil {
			n.Errors++
			continue
		}
		cp := filepath.Join(path, e.Name())
		c := &Node{Name: e.Name(), ModTime: fi.ModTime(), parent: n}
		n.Children = append(n.Children, c)
		switch {
		case isLink(fi.Mode()):
			c.Link = true
			s.file(c, fi, cp)
		case fi.IsDir():
			c.IsDir = true
			if s.hasDev && !s.opt.CrossMounts {
				if d, ok := device(fi); ok && d != s.rootDev {
					c.OtherFS = true
					continue
				}
			}
			c.Size = sysStat(fi).onDisk // the directory's own blocks
			c.Folded = s.fold[e.Name()]
			select {
			case s.sem <- struct{}{}:
				wg.Add(1)
				go func(c *Node, cp string) {
					defer func() { <-s.sem; wg.Done() }()
					s.dir(c, cp, depth+1)
				}(c, cp)
			default:
				s.dir(c, cp, depth+1)
			}
		default:
			s.file(c, fi, cp)
		}
	}
	wg.Wait()
	for _, c := range n.Children {
		n.Size += c.Size
		n.Apparent += c.Apparent
		n.Files += c.Files
		n.Errors += c.Errors
		if c.ModTime.After(n.ModTime) {
			n.ModTime = c.ModTime
		}
	}
	if n.Folded {
		n.Children = nil
	} else {
		n.Sort(BySize)
	}
}

func (s *scanner) file(n *Node, fi fs.FileInfo, path string) {
	st := sysStat(fi)
	if st.hasID && st.nlink > 1 {
		s.mu.Lock()
		dup := s.seen[st.id]
		s.seen[st.id] = true
		s.mu.Unlock()
		if dup {
			n.Files = 1 // a second name for data already counted
			return
		}
	}
	n.Size = st.onDisk
	n.Apparent = fi.Size()
	n.Files = 1
	s.files.Add(1)
	s.bytes.Add(st.onDisk)
	if fi.Mode().IsRegular() {
		s.mu.Lock()
		s.pushTop(FileEntry{Path: path, Size: st.onDisk, node: n})
		s.mu.Unlock()
	}
}

func (s *scanner) pushTop(f FileEntry) {
	if s.top.Len() < s.opt.TopFiles {
		heap.Push(&s.top, f)
	} else if f.Size > s.top[0].Size {
		s.top[0] = f
		heap.Fix(&s.top, 0)
	}
}

// fileHeap is a min-heap by size, so the smallest of the top N is evicted.
type fileHeap []FileEntry

func (h fileHeap) Len() int           { return len(h) }
func (h fileHeap) Less(i, j int) bool { return h[i].Size < h[j].Size }
func (h fileHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *fileHeap) Push(x any)        { *h = append(*h, x.(FileEntry)) }
func (h *fileHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
