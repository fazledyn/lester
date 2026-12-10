// Package version holds Lester's build metadata.
//
// The release version is maintained in the top-level VERSION file. Release
// builds stamp it (plus commit and date) in via -ldflags; see the Makefile.
// Plain `go build` / `go install` builds fall back to the defaults below and
// to the module/VCS info Go embeds in the binary.
package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

// Set with -ldflags "-X github.com/fazledyn/lester/internal/version.Version=..."
var (
	Version = "0.1.0-dev" // keep in sync with ../../VERSION
	Commit  = ""
	Date    = ""
)

// Info is the full build metadata.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	Date      string `json:"date,omitempty"`
	GoVersion string `json:"go"`
	Platform  string `json:"platform"`
}

// Get returns build metadata, filling gaps from embedded VCS info.
func Get() Info {
	i := Info{Version: Version, Commit: Commit, Date: Date, GoVersion: runtime.Version(),
		Platform: runtime.GOOS + "/" + runtime.GOARCH}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if i.Version == "0.1.0-dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			i.Version = bi.Main.Version // go install module@vX.Y.Z
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if i.Commit == "" && len(s.Value) >= 7 {
					i.Commit = s.Value[:7]
				}
			case "vcs.time":
				if i.Date == "" {
					i.Date = s.Value
				}
			}
		}
	}
	return i
}

// Short is "lester 0.1.0 (abc1234)".
func Short() string {
	i := Get()
	if i.Commit != "" {
		return fmt.Sprintf("lester %s (%s)", i.Version, i.Commit)
	}
	return "lester " + i.Version
}

// Long is the multi-line form printed by `lester version`.
func Long() string {
	i := Get()
	s := fmt.Sprintf("lester %s\n  commit:   %s\n  built:    %s\n  go:       %s\n  platform: %s\n",
		i.Version, orNA(i.Commit), orNA(i.Date), i.GoVersion, i.Platform)
	return s
}

func orNA(s string) string {
	if s == "" {
		return "n/a"
	}
	return s
}
