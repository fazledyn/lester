// Package catalog is the declarative list of things Lester can clean
// (PLAN.md §7). Every OS's targets are compiled on every OS (the file names
// carry no build tags) and filtered at runtime, so all of them can be
// listed and tested anywhere.
package catalog

import (
	"context"
	"fmt"
	"time"

	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
)

// Ctx is shorthand for context.Context in catalog literals.
type Ctx = context.Context

// Category groups targets in the UI.
type Category string

const (
	System     Category = "system"
	UserCaches Category = "caches"
	Logs       Category = "logs"
	Trash      Category = "trash"
	Browsers   Category = "browsers"
	DevTools   Category = "devtools"
	PkgMgrs    Category = "packages"
	Containers Category = "containers"
	WSL        Category = "wsl"
)

// Categories in display order, with titles.
var Categories = []struct {
	ID    Category
	Title string
}{
	{Trash, "Trash"},
	{UserCaches, "User caches"},
	{Logs, "Logs & crash reports"},
	{Browsers, "Browsers"},
	{DevTools, "Developer tools"},
	{PkgMgrs, "Package managers"},
	{Containers, "Containers"},
	{System, "System"},
	{WSL, "WSL"},
}

// Title returns a category's display name.
func (c Category) Title() string {
	for _, x := range Categories {
		if x.ID == c {
			return x.Title
		}
	}
	return string(c)
}

// Risk says how much cleaning a target costs the user.
type Risk int

const (
	Safe     Risk = iota // preselected
	Moderate             // re-download/rebuild cost; preselected with --aggressive
	Advanced             // system-level or slow; never preselected
	// Extreme removes things that cannot be recreated from a cache (stopped
	// containers and their logs, all build cache). Never preselected except
	// with --extreme, and always confirmed separately, listing every item.
	Extreme
)

func (r Risk) String() string {
	return [...]string{"safe", "moderate", "advanced", "extreme"}[r]
}

// Item is one thing a target will remove, listed for confirmation (a
// container, for example). ID is what the target's Run acts on.
type Item struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// MarshalText makes Risk print as a word in JSON.
func (r Risk) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// Paths maps an OS ("darwin", "linux", "windows", or "*" for all) to
// path patterns. Patterns expand ~, $VAR and %VAR%, and may use doublestar
// globs. Each match is deleted (use "dir/*" to empty a directory but keep it).
type Paths map[string][]string

// Env is what custom Size/Run functions get to work with.
type Env struct {
	Info   *platform.Info
	Guard  *safety.Guard
	DryRun bool
	Log    *oplog.Log
	// Exec runs a command and returns its combined output.
	Exec func(ctx context.Context, argv ...string) (string, error)
	// Remove deletes the target's resolved paths through fsutil.SafeRemove
	// and returns bytes freed (used by Run funcs that wrap a deletion).
	Remove func(ctx context.Context) (int64, error)
	// Items are the entries the user confirmed (from Target.List at scan
	// time). A Run that has a List acts on these and nothing else.
	Items []Item
}

// Target is one thing Lester can clean.
type Target struct {
	ID       string
	Category Category
	Name     string
	Help     string
	Risk     Risk
	Root     bool     // needs elevation
	OS       []string // empty: every OS that has Paths for it, or all
	WSLOnly  bool
	Hint     bool // informational: sized and shown, never cleaned
	// UpTo: the size is the most cleaning can free (the tool's own command
	// removes only part of it: unreferenced packages, old journal entries).
	UpTo bool

	// Generic targets sweep a whole cache directory. Matches that contain
	// (or equal) a path claimed by a more specific target are dropped so
	// nothing is counted twice; Exclude patterns are dropped as well.
	Generic bool
	Exclude []string

	Paths     Paths
	OlderThan time.Duration // only files older than this

	// Cmd runs these commands instead of deleting Paths when Cmd[0][0] is
	// on PATH. Paths are then used for sizing (and, unless CmdOnly, as the
	// fallback when the tool is missing).
	Cmd     [][]string
	CmdOnly bool

	Size func(ctx context.Context, e *Env) (int64, error) // custom sizing
	Run  func(ctx context.Context, e *Env) (int64, error) // custom cleaning; returns bytes freed
	// List names the individual entries cleaning removes, so they can be
	// shown before confirming. Run then removes exactly those (Env.Items).
	List func(ctx context.Context, e *Env) ([]Item, error)

	Requires  []string // binaries that must exist for the target to apply
	Processes []string // owners; if running, the target is not preselected
	Distro    []string // linux distro families (debian, fedora, ...); empty = any
	Systemd   bool     // needs a running systemd (journald, coredumps)
}

// AppliesTo reports whether t is relevant on this machine (before looking
// at the file system).
func (t *Target) AppliesTo(i *platform.Info) bool {
	if t.WSLOnly && !i.IsWSL {
		return false
	}
	if len(t.OS) > 0 && !contains(t.OS, i.OS) {
		return false
	}
	if len(t.OS) == 0 && t.Paths != nil && t.Paths[i.OS] == nil && t.Paths["*"] == nil && t.Cmd == nil && t.Run == nil {
		return false
	}
	if t.Systemd && !i.Systemd {
		return false
	}
	if len(t.Distro) > 0 && !contains(t.Distro, i.DistroLike) {
		return false
	}
	for _, b := range t.Requires {
		if !i.Has(b) {
			return false
		}
	}
	return true
}

// PathsFor returns the raw patterns for an OS.
func (t *Target) PathsFor(goos string) []string {
	return append(append([]string{}, t.Paths["*"]...), t.Paths[goos]...)
}

// UsesCmd reports whether the native command will be used on this machine.
func (t *Target) UsesCmd(i *platform.Info) bool {
	return len(t.Cmd) > 0 && i.Has(t.Cmd[0][0])
}

// Preselected reports whether t starts selected.
func (t *Target) Preselected(aggressive bool) bool {
	if t.Hint {
		return false
	}
	return t.Risk == Safe || (aggressive && t.Risk == Moderate)
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// All returns every target in the catalog.
func All() []*Target {
	var all []*Target
	for _, group := range [][]*Target{commonTargets(), browserTargets(), macTargets(), linuxTargets(), windowsTargets(), wslTargets()} {
		all = append(all, group...)
	}
	return all
}

// For returns the targets that apply to this machine, minus disabled IDs.
func For(i *platform.Info, disabled []string) []*Target {
	var out []*Target
	for _, t := range All() {
		if t.AppliesTo(i) && !contains(disabled, t.ID) {
			out = append(out, t)
		}
	}
	return out
}

// ByID finds a target.
func ByID(id string) *Target {
	for _, t := range All() {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Settings are user-tunable thresholds from config.toml.
type Settings struct {
	LogAgeDays int // journald and log age limits
	TmpAgeDays int // /tmp, /var/tmp age limit
}

// Apply adjusts targets for the user's settings. Targets are built fresh by
// All(), so they can be changed in place.
func (s Settings) Apply(ts []*Target) {
	for _, t := range ts {
		switch t.ID {
		case "linux.journal":
			if s.LogAgeDays > 0 {
				t.Name = fmt.Sprintf("Systemd journal (older than %d days)", s.LogAgeDays)
				t.Help = fmt.Sprintf("journalctl --vacuum-time=%dd. Size shown is the whole journal.", s.LogAgeDays)
				t.Cmd = [][]string{{"journalctl", fmt.Sprintf("--vacuum-time=%dd", s.LogAgeDays)}}
			}
		case "linux.tmp":
			if s.TmpAgeDays > 0 {
				t.OlderThan = time.Duration(s.TmpAgeDays) * 24 * time.Hour
				t.Help = fmt.Sprintf("Files in /tmp and /var/tmp untouched for %d days. Sockets and pipes are always kept.", s.TmpAgeDays)
			}
		}
	}
}
