package cli

import (
	"encoding/json"
	"fmt"

	"github.com/fazledyn/lester/internal/version"
	"github.com/spf13/cobra"
)

func newVersionCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:         "version",
		Short:       "Print version, commit, build date and platform",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"allowRoot": "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			if g.JSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(version.Get())
			}
			fmt.Fprint(out, version.Long())
			return nil
		},
	}
}
