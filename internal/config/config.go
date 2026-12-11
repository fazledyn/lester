// Package config loads and saves Lester's config.toml.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// FileName is the config file inside the config directory.
const FileName = "config.toml"

// Config mirrors config.toml (PLAN.md §12).
type Config struct {
	Clean   Clean   `toml:"clean"`
	Analyze Analyze `toml:"analyze"`
	UI      UI      `toml:"ui"`
}

type Clean struct {
	LogAgeDays      int      `toml:"log_age_days"`
	TmpAgeDays      int      `toml:"tmp_age_days"`
	Preselect       []string `toml:"preselect"`
	DisabledTargets []string `toml:"disabled_targets"`
}

type Analyze struct {
	Fold     []string `toml:"fold"`
	TopFiles int      `toml:"top_files"`
}

type UI struct {
	Color string `toml:"color"` // auto|always|never
	ASCII bool   `toml:"ascii"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Clean: Clean{LogAgeDays: 14, TmpAgeDays: 10, Preselect: []string{"safe"}},
		Analyze: Analyze{
			Fold:     []string{"node_modules", ".git", "target", ".venv", "venv", "__pycache__", "DerivedData", "Pods", ".gradle", ".cache"},
			TopFiles: 50,
		},
		UI: UI{Color: "auto"},
	}
}

const template = `# Lester configuration. See PLAN.md / README for details.

[clean]
log_age_days = 14          # journald / rotated-logs threshold
tmp_age_days = 10          # /tmp, /var/tmp threshold
preselect = ["safe"]       # or ["safe", "moderate"] (same as --aggressive)
disabled_targets = []      # catalog IDs never shown, e.g. ["dev.gradle"]

[analyze]
fold = ["node_modules", ".git", "target", ".venv", "venv", "__pycache__", "DerivedData", "Pods", ".gradle", ".cache"]
top_files = 50

[ui]
color = "auto"             # auto | always | never
ascii = false              # ASCII-only bars and checkboxes
`

// Load reads dir/config.toml over the defaults. A missing file is created
// from the commented template; a malformed one is an error.
func Load(dir string) (Config, error) { return load(dir, true) }

// Read is Load without creating the template (used when running as root,
// which must not leave root-owned files in the user's home).
func Read(dir string) (Config, error) { return load(dir, false) }

func load(dir string, create bool) (Config, error) {
	c := Default()
	p := filepath.Join(dir, FileName)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return c, nil
		}
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			_ = os.WriteFile(p, []byte(template), 0o644)
		}
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(b), &c); err != nil {
		return c, fmt.Errorf("%s: %w", p, err)
	}
	return c, nil
}

// PreselectModerate reports whether Moderate targets start selected.
func (c Config) PreselectModerate() bool {
	for _, p := range c.Clean.Preselect {
		if p == "moderate" {
			return true
		}
	}
	return false
}
