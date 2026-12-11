package safety

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/fazledyn/lester/internal/platform"
)

// WhitelistFile is the whitelist's name inside the config directory.
const WhitelistFile = "whitelist"

// Whitelist is a set of user-protected path patterns. One doublestar glob
// per line; "~", $VAR and %VAR% are expanded; "#" starts a comment. An entry
// protects the matching path, everything below it, and every ancestor that
// would delete it.
type Whitelist struct {
	Path     string
	Patterns []string // expanded, slash-separated
	Raw      []string // as written
	fold     bool
}

// LoadWhitelist reads dir/whitelist. A missing file is an empty whitelist.
// Any other problem (unreadable file, bad pattern) is an error: callers must
// abort rather than run without the user's protections.
func LoadWhitelist(info *platform.Info, dir string) (*Whitelist, error) {
	w := &Whitelist{Path: filepath.Join(dir, WhitelistFile), fold: info.OS != "linux"}
	f, err := os.Open(w.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return w, nil
	}
	if err != nil {
		return nil, fmt.Errorf("whitelist %s unreadable, refusing to continue: %w", w.Path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if err := w.add(info, line); err != nil {
			return nil, fmt.Errorf("whitelist %s line %d: %w", w.Path, n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("whitelist %s unreadable, refusing to continue: %w", w.Path, err)
	}
	return w, nil
}

// WhitelistFromPatterns builds a whitelist from patterns as written (the
// elevated helper gets them in its plan instead of reading the file).
func WhitelistFromPatterns(info *platform.Info, raws []string) (*Whitelist, error) {
	w := &Whitelist{Path: "(from plan)", fold: info.OS != "linux"}
	for _, raw := range raws {
		if err := w.add(info, raw); err != nil {
			return nil, fmt.Errorf("whitelist: %w", err)
		}
	}
	return w, nil
}

func (w *Whitelist) add(info *platform.Info, raw string) error {
	exp, ok := info.Expand(raw)
	if !ok {
		return fmt.Errorf("%q uses an unset variable", raw)
	}
	pat := filepath.ToSlash(exp)
	if !doublestar.ValidatePattern(pat) {
		return fmt.Errorf("%q is not a valid pattern", raw)
	}
	w.Raw = append(w.Raw, raw)
	w.Patterns = append(w.Patterns, w.n(pat))
	return nil
}

func (w *Whitelist) n(s string) string {
	if w.fold {
		return strings.ToLower(s)
	}
	return s
}

// Protects reports whether deleting p would delete something whitelisted.
func (w *Whitelist) Protects(p string) (string, bool) {
	if w == nil {
		return "", false
	}
	sp := w.n(filepath.ToSlash(p))
	for i, pat := range w.Patterns {
		// p itself or one of its ancestors matches the pattern.
		for q := sp; ; {
			if ok, _ := doublestar.Match(pat, q); ok {
				return w.Raw[i], true
			}
			parent := slashDir(q)
			if parent == q {
				break
			}
			q = parent
		}
		// p is an ancestor of something the pattern could match.
		if couldMatchBelow(pat, sp) {
			return w.Raw[i], true
		}
	}
	return "", false
}

func slashDir(p string) string {
	i := strings.LastIndex(p, "/")
	switch {
	case i < 0:
		return p
	case i == 0:
		return "/"
	}
	d := p[:i]
	if strings.HasSuffix(d, ":") { // C:
		return d + "/"
	}
	return d
}

// couldMatchBelow reports whether pattern could match some path strictly
// below dir, by matching segment by segment.
func couldMatchBelow(pattern, dir string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	ds := strings.Split(strings.Trim(dir, "/"), "/")
	for i, d := range ds {
		if i >= len(ps) {
			return false // pattern is shorter: it can only match dir or above
		}
		if ps[i] == "**" {
			return true
		}
		if ok, _ := doublestar.Match(ps[i], d); !ok {
			return false
		}
	}
	return len(ps) > len(ds)
}
