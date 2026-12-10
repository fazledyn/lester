package cli

import (
	"fmt"
	"strings"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/spf13/cobra"
)

type targetRow struct {
	ID       string       `json:"id"`
	Category string       `json:"category"`
	Name     string       `json:"name"`
	Risk     catalog.Risk `json:"risk"`
	Admin    bool         `json:"needs_admin"`
	InfoOnly bool         `json:"info_only"`
	Method   string       `json:"method"`
	OS       []string     `json:"os"`
	Help     string       `json:"help,omitempty"`
}

func newTargetsCmd(g *globals) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "targets",
		Short: "List everything Lester knows how to clean on this machine",
		Long:  "List cleanup targets and their IDs (for 'lester clean --only'). Use 'lester clean --dry-run' to see sizes.",
		Example: `  lester targets
  lester targets --all --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := platform.Detect()
			ts := catalog.For(info, nil)
			if all {
				ts = catalog.All()
			}
			var rows []targetRow
			for _, t := range ts {
				rows = append(rows, targetRow{
					ID: t.ID, Category: string(t.Category), Name: t.Name, Risk: t.Risk, Admin: t.Root,
					InfoOnly: t.Hint, Method: method(t, info), OS: targetOS(t), Help: t.Help,
				})
			}
			out := cmd.OutOrStdout()
			if g.JSON {
				return writeJSON(out, rows)
			}
			fmt.Fprintf(out, "%-28s %-11s %-9s %-6s %-8s %s\n", "ID", "CATEGORY", "RISK", "ADMIN", "METHOD", "NAME")
			for _, r := range rows {
				admin := ""
				if r.Admin {
					admin = "yes"
				}
				risk := r.Risk.String()
				if r.InfoOnly {
					risk = "info"
				}
				fmt.Fprintf(out, "%-28s %-11s %-9s %-6s %-8s %s\n", r.ID, r.Category, risk, admin, r.Method, r.Name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include targets for every OS, not just this one")
	return cmd
}

func method(t *catalog.Target, info *platform.Info) string {
	switch {
	case t.Hint:
		return "info"
	case t.Run != nil:
		return "builtin"
	case t.UsesCmd(info):
		return "command"
	case t.CmdOnly:
		return "command"
	}
	return "delete"
}

func targetOS(t *catalog.Target) []string {
	if len(t.OS) > 0 {
		return t.OS
	}
	var os []string
	for k := range t.Paths {
		if k == "*" {
			return []string{"darwin", "linux", "windows"}
		}
		os = append(os, k)
	}
	if len(os) == 0 {
		return []string{"darwin", "linux", "windows"}
	}
	return sortStrings(os)
}

func sortStrings(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if strings.Compare(s[j], s[i]) < 0 {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}
