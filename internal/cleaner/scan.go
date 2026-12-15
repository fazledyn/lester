// Package cleaner scans catalog targets on this machine and cleans the
// selected ones (PLAN.md §8).
package cleaner

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/fsutil"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

// Candidate is one resolved path of a target.
type Candidate struct {
	Path string      `json:"path"`
	Root string      `json:"-"` // deletion must stay strictly inside this
	Size fsutil.Size `json:"size"`
}

// Result is what a scan found for one target.
type Result struct {
	Target     *catalog.Target `json:"-"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Category   string          `json:"category"`
	Risk       catalog.Risk    `json:"risk"`
	Root       bool            `json:"needs_admin"`
	Hint       bool            `json:"info_only"`
	UpTo       bool            `json:"size_is_upper_bound,omitempty"` // Bytes is the most this can free
	Bytes      int64           `json:"bytes"`                         // -1: unknown
	Partial    bool            `json:"partial,omitempty"`
	Candidates []Candidate     `json:"paths,omitempty"`
	Items      []catalog.Item  `json:"items,omitempty"` // what cleaning removes, for confirmation (Target.List)
	UsesCmd    bool            `json:"uses_command,omitempty"`
	Running    []string        `json:"running,omitempty"`
	Err        string          `json:"error,omitempty"`
	Selected   bool            `json:"selected"`
}

// Engine scans and cleans.
type Engine struct {
	Info       *platform.Info
	Guard      *safety.Guard
	Log        *oplog.Log
	Aggressive bool // preselect Moderate targets too
	Extreme    bool // preselect Extreme targets too (--extreme)
	// ExtremeConfirmed must be set once the user has confirmed the Extreme
	// items separately (or passed --extreme with --yes). Without it Clean
	// skips them, whatever is selected.
	ExtremeConfirmed bool
	Timeout          time.Duration // per-target sizing limit
	// Exec runs a command; replaceable in tests.
	Exec func(ctx context.Context, argv ...string) (string, error)
	// ExecUser runs a command as the user who invoked sudo (Unix).
	ExecUser func(ctx context.Context, argv ...string) (string, error)
	// Running lists running process names; replaceable in tests.
	Running func(ctx context.Context) map[string]bool
	// Elevate cleans admin-only targets in an elevated helper. nil means
	// such targets are skipped with instructions.
	Elevate func(ctx context.Context, ids []string, dry bool) ([]Outcome, error)
	// Claim is every target that applies to this machine (disabled ones
	// included). Folders they own are never swept up by broader targets,
	// even when they are not part of this scan.
	Claim []*catalog.Target
}

// New returns an Engine with real command execution.
func New(info *platform.Info, g *safety.Guard, log *oplog.Log) *Engine {
	return &Engine{Info: info, Guard: g, Log: log, Timeout: 60 * time.Second, Exec: runCommand, ExecUser: RunAsInvokingUser, Running: runningProcesses,
		Claim: catalog.For(info, nil)}
}

func runCommand(ctx context.Context, argv ...string) (string, error) {
	return runCommandAs(ctx, false, argv...)
}

// RunAsInvokingUser runs a command as the user who started `sudo lester`,
// so user-level tools (npm, brew, go) act on that user's files, not root's.
func RunAsInvokingUser(ctx context.Context, argv ...string) (string, error) {
	return runCommandAs(ctx, true, argv...)
}

func runCommandAs(ctx context.Context, asUser bool, argv ...string) (string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if asUser {
		if err := dropToInvokingUser(cmd); err != nil {
			return "", err
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		if msg != "" {
			return string(out), &cmdError{argv: argv, err: err, out: msg}
		}
		return string(out), err
	}
	return string(out), nil
}

type cmdError struct {
	argv []string
	err  error
	out  string
}

func (e *cmdError) Error() string {
	return strings.Join(e.argv, " ") + ": " + e.err.Error() + ": " + e.out
}

// execFor picks how a target's commands run: admin targets as the current
// (elevated) user, everything else as the invoking user when under sudo.
func (e *Engine) execFor(t *catalog.Target) func(context.Context, ...string) (string, error) {
	if !t.Root && e.Info.IsElevated && underSudo() && e.ExecUser != nil {
		return e.ExecUser
	}
	return e.Exec
}

func (e *Engine) env(t *catalog.Target, dry bool, cands []Candidate, items []catalog.Item) *catalog.Env {
	return &catalog.Env{
		Info: e.Info, Guard: e.Guard, DryRun: dry, Log: e.Log, Exec: e.execFor(t), Items: items,
		Remove: func(ctx context.Context) (int64, error) {
			freed, errs, failed := e.removeCandidates(ctx, t, cands, dry)
			if failed {
				return freed, errors.New(strings.Join(errs, "; "))
			}
			return freed, nil
		},
	}
}

// Resolve expands a target's patterns into existing paths. The error is
// the first I/O problem met (typically permission denied); matches found
// despite it are still returned.
func (e *Engine) Resolve(t *catalog.Target) ([]Candidate, error) {
	var firstErr error
	var out []Candidate
	seen := map[string]bool{}
	var excl, exclGlobs []string
	for _, x := range t.Exclude {
		if p, ok := e.Info.Expand(x); ok {
			if strings.ContainsAny(p, "*?[{") {
				exclGlobs = append(exclGlobs, p)
			} else {
				excl = append(excl, p)
			}
		}
	}
	for _, raw := range t.PathsFor(e.Info.OS) {
		pat, ok := e.Info.Expand(raw)
		if !ok {
			continue
		}
		root := patternRoot(pat)
		matches, err := doublestar.FilepathGlob(pat, doublestar.WithNoFollow(), doublestar.WithFailOnIOErrors())
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			// Retry ignoring unreadable directories to keep what is reachable.
			if matches, err = doublestar.FilepathGlob(pat, doublestar.WithNoFollow()); err != nil {
				continue
			}
		}
		for _, m := range matches {
			m = filepath.Clean(m)
			if seen[m] || under(m, excl) || matchesAny(m, exclGlobs) {
				continue
			}
			seen[m] = true
			out = append(out, Candidate{Path: m, Root: root})
		}
	}
	return out, firstErr
}

// accessError turns a resolve error into advice for the user.
func (e *Engine) accessError(t *catalog.Target, err error) string {
	if !errors.Is(err, fs.ErrPermission) {
		return err.Error()
	}
	switch {
	case t.Root && !e.Info.IsElevated:
		return "permission denied (needs admin)"
	case e.Info.OS == "darwin":
		return "macOS blocked access: give your terminal Full Disk Access (System Settings > Privacy & Security)"
	}
	return "permission denied"
}

// patternRoot is the directory a pattern's matches must stay inside: the
// static part before the first glob segment, or the parent of a literal.
func patternRoot(pat string) string {
	if !strings.ContainsAny(pat, "*?[{") {
		return filepath.Dir(pat)
	}
	b, _ := doublestar.SplitPattern(filepath.ToSlash(pat))
	return filepath.Clean(filepath.FromSlash(b))
}

func matchesAny(p string, globs []string) bool {
	for _, g := range globs {
		if ok, _ := doublestar.PathMatch(g, p); ok {
			return true
		}
	}
	return false
}

func under(p string, dirs []string) bool {
	for _, d := range dirs {
		if p == d || strings.HasPrefix(p, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Event reports scan or clean progress.
type Event struct {
	ID    string
	Name  string
	Done  bool
	Bytes int64
}

// Scan resolves and sizes targets in parallel. progress may be nil.
func (e *Engine) Scan(ctx context.Context, targets []*catalog.Target, progress func(Event)) []*Result {
	// Resolve everything first so overlaps can be removed before sizing.
	results := make([]*Result, len(targets))
	inScan := map[string]bool{}
	for _, t := range targets {
		inScan[t.ID] = true
	}
	// Folders that belong to a specific target, including targets left out
	// by --only, --category or disabled_targets: a broader target must never
	// sweep them up, or it would bypass that target's risk level, running-app
	// check or the user's choice to leave it alone.
	var owned []string
	for _, t := range e.Claim {
		if t.Generic || inScan[t.ID] {
			continue
		}
		cands, _ := e.Resolve(t)
		for _, c := range cands {
			owned = append(owned, c.Path)
		}
	}
	type cand struct {
		r *Result
		c Candidate
	}
	var all []cand
	for i, t := range targets {
		r := &Result{Target: t, ID: t.ID, Name: t.Name, Category: string(t.Category), Risk: t.Risk, Root: t.Root, Hint: t.Hint, UpTo: t.UpTo}
		r.UsesCmd = t.UsesCmd(e.Info)
		if !t.Generic {
			cands, err := e.Resolve(t)
			e.noteResolveErr(r, err, len(cands))
			for _, c := range cands {
				all = append(all, cand{r, c})
			}
		}
		results[i] = r
	}
	// A specific candidate that contains another target's folder is dropped
	// (that target handles the inner part, with its own checks); identical
	// paths go to the first target.
	claimed := map[string]bool{}
	var specific []string
	for i, x := range all {
		if claimed[x.c.Path] || strictlyContainsAny(x.c.Path, owned) {
			continue
		}
		inner := false
		for j, y := range all {
			if j != i && y.r != x.r && strictlyContains(x.c.Path, y.c.Path) {
				inner = true
				break
			}
		}
		if inner {
			continue
		}
		claimed[x.c.Path] = true
		specific = append(specific, x.c.Path)
		x.r.Candidates = append(x.r.Candidates, x.c)
	}
	specific = append(specific, owned...)
	for _, r := range results {
		if !r.Target.Generic {
			continue
		}
		cands, err := e.Resolve(r.Target)
		e.noteResolveErr(r, err, len(cands))
		for _, c := range cands {
			if !claimed[c.Path] && !containsAny(c.Path, specific) {
				claimed[c.Path] = true
				r.Candidates = append(r.Candidates, c)
			}
		}
	}

	running := e.Running(ctx)
	sem := make(chan struct{}, max(4, runtime.NumCPU()))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, r := range results {
		wg.Add(1)
		go func(r *Result) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			e.size(ctx, r)
			r.Running = whichRunning(running, r.Target.Processes)
			r.Selected = e.preselect(r)
			if progress != nil {
				mu.Lock()
				progress(Event{ID: r.ID, Name: r.Name, Done: true, Bytes: r.Bytes})
				mu.Unlock()
			}
		}(r)
	}
	wg.Wait()

	// Keep only targets with something to clean (or worth showing).
	var out []*Result
	for _, r := range results {
		if r.Bytes != 0 || r.Err != "" {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return catIndex(out[i].Category) < catIndex(out[j].Category) })
	return out
}

func (e *Engine) noteResolveErr(r *Result, err error, found int) {
	if err == nil {
		return
	}
	if found == 0 {
		r.Err = e.accessError(r.Target, err)
	} else {
		r.Partial = true
	}
}

func containsAny(dir string, paths []string) bool {
	for _, p := range paths {
		if p == dir || strings.HasPrefix(p, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// strictlyContains reports whether p lies inside dir (not dir itself).
func strictlyContains(dir, p string) bool {
	return strings.HasPrefix(p, dir+string(filepath.Separator))
}

func strictlyContainsAny(dir string, paths []string) bool {
	for _, p := range paths {
		if strictlyContains(dir, p) {
			return true
		}
	}
	return false
}

func catIndex(c string) int {
	for i, x := range catalog.Categories {
		if string(x.ID) == c {
			return i
		}
	}
	return len(catalog.Categories)
}

func (e *Engine) size(ctx context.Context, r *Result) {
	t := r.Target
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()
	if r.Err != "" {
		return
	}
	if t.Size != nil {
		n, err := t.Size(ctx, e.env(t, true, r.Candidates, nil))
		if err != nil {
			r.Err = err.Error()
		}
		r.Bytes = n
		if t.List != nil && err == nil {
			items, err := t.List(ctx, e.env(t, true, nil, nil))
			if err != nil {
				r.Err = err.Error()
			}
			r.Items = items
			if len(items) == 0 {
				r.Bytes = 0 // nothing to remove, whatever the estimate says
			}
		}
		return
	}
	opts := fsutil.SizeOpts{OlderThan: t.OlderThan}
	for i := range r.Candidates {
		s, err := fsutil.DirSize(ctx, r.Candidates[i].Path, opts)
		r.Candidates[i].Size = s
		r.Bytes += s.OnDisk
		if err != nil {
			r.Partial = true
			if ctx.Err() != nil {
				break // timed out or cancelled: the rest would fail too
			}
		}
	}
	if len(r.Candidates) == 0 && (t.Run != nil || (r.UsesCmd && len(t.PathsFor(e.Info.OS)) == 0)) {
		r.Bytes = -1 // command-only target: size unknown until it runs
	}
	if r.Bytes == 0 && len(r.Candidates) > 0 {
		r.Candidates = nil
	}
}

func (e *Engine) preselect(r *Result) bool {
	t := r.Target
	want := t.Preselected(e.Aggressive) || (e.Extreme && t.Risk == catalog.Extreme && !t.Hint)
	if !want || r.Err != "" || len(r.Running) > 0 {
		return false
	}
	if t.Root && !e.Info.IsElevated {
		return false // admin items are opt-in
	}
	if t.CmdOnly && !r.UsesCmd {
		return false
	}
	return true
}

// ApplySelection adjusts the preselection for explicit user choices:
// only (exact IDs, any risk), noElevate (drop admin items), and admin items
// stay unselected by default unless already elevated or named in only.
func ApplySelection(results []*Result, only []string, noElevate, elevated bool) {
	in := map[string]bool{}
	for _, id := range only {
		in[id] = true
	}
	for _, r := range results {
		if len(only) > 0 {
			r.Selected = !r.Hint && in[r.ID]
		}
		if r.Root && (noElevate || (!elevated && len(only) == 0)) {
			r.Selected = false
		}
	}
}

// Selectable reports whether the user may tick r.
func Selectable(r *Result, noElevate bool) bool {
	return !r.Hint && r.Err == "" && !(r.Root && noElevate)
}
