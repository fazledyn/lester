// Package safety is the single gate in front of every deletion
// (PLAN.md §6). Guard.Validate must approve a path before fsutil removes it.
package safety

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/fazledyn/lester/internal/platform"
)

// ErrRefused wraps every rejection so callers can tell a safety refusal
// from an I/O error with errors.Is.
var ErrRefused = errors.New("refused by safety check")

func refuse(path, why string) error {
	return fmt.Errorf("%w: %s: %s", ErrRefused, path, why)
}

// Guard holds the per-platform rules.
type Guard struct {
	os         string
	home       string
	fold       bool              // case-insensitive file system semantics (darwin, windows)
	bareRoots  []string          // never deletable themselves
	deny       []string          // nothing at or below these...
	denyWhy    map[string]string // friendlier reasons for some deny entries
	allow      []string          // ...unless at or below one of these
	protected  []string          // nothing at or below these
	stdFolders []string          // these folders themselves are protected
	whitelist  *Whitelist
	resolve    func(string) (string, error) // filepath.EvalSymlinks; replaceable in tests
	mountPoint func(string) bool
}

// New builds a Guard for the platform. wl may be nil (no whitelist).
func New(info *platform.Info, wl *Whitelist) *Guard {
	g := &Guard{
		os: info.OS, home: filepath.Clean(info.Home), whitelist: wl,
		fold:       info.OS == "darwin" || info.OS == "windows",
		resolve:    filepath.EvalSymlinks,
		mountPoint: isMountPoint,
	}
	rules(g, info) // per-OS file
	h := g.home
	j := func(p ...string) string { return filepath.Join(append([]string{h}, p...)...) }
	g.bareRoots = append(g.bareRoots, h)
	g.protected = append(g.protected,
		j(".ssh"), j(".gnupg"), j(".aws"), j(".azure", "credentials"), j(".kube", "config"),
		j(".docker", "config.json"), j(".netrc"), j(".password-store"), j(".config", "gh"),
	)
	g.stdFolders = append(g.stdFolders,
		j("Documents"), j("Desktop"), j("Pictures"), j("Music"), j("Videos"), j("Movies"), j("Downloads"),
		j(".config"), j(".local"), j(".local", "share"), j(".local", "state"), j(".cache"), j("Library"),
		j("AppData"), j("AppData", "Local"), j("AppData", "Roaming"),
	)
	return g
}

// WhitelistPatterns returns the whitelist entries as written.
func (g *Guard) WhitelistPatterns() []string {
	if g.whitelist == nil {
		return nil
	}
	return append([]string(nil), g.whitelist.Raw...)
}

// Validate reports whether path may be deleted as part of an operation
// confined to allowedRoot. path must lie strictly inside allowedRoot.
func (g *Guard) Validate(path, allowedRoot string) error {
	if err := g.syntax(path); err != nil {
		return err
	}
	if err := g.syntax(allowedRoot); err != nil {
		return fmt.Errorf("allowed root: %w", err)
	}
	if !g.strictlyWithin(path, allowedRoot) {
		return refuse(path, "outside the allowed root "+allowedRoot)
	}
	if err := g.checkLexical(path); err != nil {
		return err
	}

	// Resolve symlinks in every ancestor (not the leaf: a symlink leaf is
	// removed as a link). Resolution can only add reasons to refuse.
	parent, base := filepath.Dir(path), filepath.Base(path)
	rParent, err := g.resolve(parent)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return refuse(path, "parent directory does not exist")
		}
		return refuse(path, "cannot resolve parent: "+err.Error())
	}
	rRoot, err := g.resolve(allowedRoot)
	if err != nil {
		return refuse(path, "cannot resolve allowed root: "+err.Error())
	}
	resolved := filepath.Join(rParent, base)
	if !g.strictlyWithin(resolved, rRoot) {
		return refuse(path, "a symlink in its parents points outside "+allowedRoot)
	}
	if resolved != path {
		if err := g.checkLexical(resolved); err != nil {
			return err
		}
	}
	if g.mountPoint(path) {
		return refuse(path, "is a mount point")
	}
	return nil
}

// syntax: non-empty, absolute, clean, no control characters, no "..".
func (g *Guard) syntax(p string) error {
	if p == "" {
		return refuse(p, "empty path")
	}
	for _, r := range p {
		if r == 0 || unicode.IsControl(r) {
			return refuse(p, "contains control characters")
		}
	}
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator }) {
		if part == ".." {
			return refuse(p, `contains ".."`)
		}
	}
	if !isAbs(p) {
		return refuse(p, "not an absolute path")
	}
	if filepath.Clean(p) != p {
		return refuse(p, "not a clean path")
	}
	return nil
}

// checkLexical applies the root, deny, protected and whitelist rules.
func (g *Guard) checkLexical(p string) error {
	if isVolumeRoot(p) {
		return refuse(p, "is a file system root")
	}
	for _, r := range g.bareRoots {
		if g.same(p, r) {
			return refuse(p, "is a top-level system or home directory")
		}
	}
	for _, d := range g.deny {
		if g.within(p, d) && !g.allowed(p) {
			if why := g.denyWhy[d]; why != "" {
				return refuse(p, why)
			}
			return refuse(p, "is inside protected system location "+d)
		}
	}
	for _, d := range g.protected {
		if g.within(p, d) {
			return refuse(p, "is protected user data ("+d+")")
		}
	}
	// Deleting a folder deletes everything in it, so a folder that contains
	// protected data or a system location is protected too.
	for _, d := range g.protected {
		if g.strictlyWithin(d, p) {
			return refuse(p, "contains protected user data ("+d+")")
		}
	}
	for _, d := range g.deny {
		if g.strictlyWithin(d, p) {
			return refuse(p, "contains protected system location "+d)
		}
	}
	for _, d := range g.stdFolders {
		if g.same(p, d) {
			return refuse(p, "is a standard user folder")
		}
	}
	if g.whitelist != nil {
		if pat, ok := g.whitelist.Protects(p); ok {
			return refuse(p, "is whitelisted ("+pat+")")
		}
	}
	return nil
}

func (g *Guard) allowed(p string) bool {
	for _, a := range g.allow {
		if g.within(p, a) {
			return true
		}
	}
	return false
}

func (g *Guard) norm(p string) string {
	if g.fold {
		return strings.ToLower(p)
	}
	return p
}

func (g *Guard) same(a, b string) bool { return g.norm(a) == g.norm(b) }

// within: a == b or a is below b.
func (g *Guard) within(a, b string) bool {
	return within(g.norm(a), g.norm(b))
}

// strictlyWithin: a is below b and not b itself.
func (g *Guard) strictlyWithin(a, b string) bool {
	return !g.same(a, b) && g.within(a, b)
}

func within(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.HasSuffix(b, string(filepath.Separator)) {
		b += string(filepath.Separator)
	}
	return strings.HasPrefix(a, b)
}

func isAbs(p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	// Reject Windows device and UNC namespaces outright.
	return !strings.HasPrefix(p, `\\`)
}

func isVolumeRoot(p string) bool {
	v := filepath.VolumeName(p)
	rest := p[len(v):]
	return rest == "" || rest == string(filepath.Separator)
}
