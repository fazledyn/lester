package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fazledyn/lester/internal/config"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/version"
	"github.com/spf13/cobra"
)

type doctorReport struct {
	Lester   version.Info   `json:"lester"`
	Platform *platform.Info `json:"platform"`
	Dirs     platform.Dirs  `json:"dirs"`
	Log      string         `json:"operation_log"`
	Config   string         `json:"config_status"`
	Terminal string         `json:"terminal"`
}

func newDoctorCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:         "doctor",
		Short:       "Show detected platform, permissions and Lester's paths",
		Long:        "Show what Lester detected about this machine. Please include this output in bug reports.",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"allowRoot": "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := platform.Detect()
			d := info.Dirs()
			r := doctorReport{
				Lester: version.Get(), Platform: info, Dirs: d,
				Log:      filepath.Join(d.State, oplog.FileName),
				Config:   "ok",
				Terminal: terminalDesc(),
			}
			if _, err := config.Load(d.Config); err != nil {
				r.Config = "error: " + err.Error()
			}
			out := cmd.OutOrStdout()
			if g.JSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(r)
			}
			yn := func(b bool) string {
				if b {
					return "yes"
				}
				return "no"
			}
			row := func(k, v string) { fmt.Fprintf(out, "  %-18s %s\n", k+":", v) }
			fmt.Fprintln(out, version.Short())
			fmt.Fprintln(out, "\nPlatform")
			row("System", info.Pretty())
			if info.Distro != "" {
				row("Distro", fmt.Sprintf("%s (family: %s)", info.Distro, info.DistroLike))
			}
			if info.IsWSL {
				row("WSL distro", info.WSLDistro)
			}
			row("Home", info.Home)
			row("Package managers", strings.Join(info.PkgMgrs, ", "))
			fmt.Fprintln(out, "\nPermissions")
			row("Elevated now", yn(info.IsElevated))
			row("Can elevate", yn(info.CanElevate))
			fmt.Fprintln(out, "\nLester paths")
			row("Config", d.Config)
			row("Config status", r.Config)
			row("Operation log", r.Log)
			row("Cache", d.Cache)
			fmt.Fprintln(out, "\nTerminal")
			row("Terminal", r.Terminal)
			return nil
		},
	}
}

func terminalDesc() string {
	parts := []string{}
	for _, k := range []string{"TERM", "TERM_PROGRAM", "WT_SESSION", "COLORTERM"} {
		if v := os.Getenv(k); v != "" {
			if k == "WT_SESSION" {
				v = "Windows Terminal"
			}
			parts = append(parts, k+"="+v)
		}
	}
	if os.Getenv("NO_COLOR") != "" {
		parts = append(parts, "NO_COLOR")
	}
	if len(parts) == 0 {
		return "unknown"
	}
	return strings.Join(parts, " ")
}
