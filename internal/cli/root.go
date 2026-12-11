// Package cli wires Lester's cobra commands.
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/termcap"
	"github.com/fazledyn/lester/internal/tui"
	"github.com/fazledyn/lester/internal/version"
	"github.com/spf13/cobra"
)

// Exit codes (PLAN.md §12).
const (
	ExitOK      = 0
	ExitError   = 1
	ExitUsage   = 2
	ExitPartial = 3
	ExitAborted = 4
)

// Global flags.
type globals struct {
	DryRun    bool
	Yes       bool
	JSON      bool
	NoColor   bool
	Debug     bool
	AllowRoot bool
	Plain     bool
	vt        bool // escape sequences work on stderr (see termcap)
}

// exitError carries a specific exit code out of a command.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func exitWith(code int, format string, a ...any) error {
	return &exitError{code: code, err: fmt.Errorf(format, a...)}
}

// tuiResult turns how an interactive screen ended into an exit code.
func tuiResult(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tui.ErrInterrupted):
		return exitWith(ExitAborted, "interrupted")
	case errors.Is(err, tui.ErrSomeFailed):
		return exitWith(ExitPartial, "some items could not be cleaned (see the log)")
	}
	return exitWith(ExitError, "%v", err)
}

const banner = `Lester finds and reclaims disk space on macOS, Linux, WSL2 and Windows.

Run it with no arguments for the interactive menu, or use a command below.
Nothing is ever deleted without a preview and a confirmation; add --dry-run
to any command to see what would happen without changing anything.`

const examples = `  lester                         open the interactive menu
  lester clean --dry-run         show what can be cleaned, delete nothing
  lester clean --all-safe --yes  clean every Safe item without prompting
  lester clean --aggressive      also preselect Moderate items (Gradle, Cargo, ...)
  lester analyze ~/Downloads     explore disk usage of a folder
  lester doctor                  show detected platform and paths
  lester version                 print version information`

func newRoot(g *globals) *cobra.Command {
	root := &cobra.Command{
		Use:           "lester",
		Short:         "Find and clean disk space, with a keyboard-driven terminal UI",
		Long:          banner,
		Example:       examples,
		Version:       version.Get().Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if g.NoColor {
				os.Setenv("NO_COLOR", "1")
			}
			if cmd.Annotations["allowRoot"] == "" && !g.AllowRoot && platform.Detect().IsElevated {
				return exitWith(ExitUsage, "refusing to run as root/Administrator: Lester elevates only the items that need it.\nRe-run as your normal user, or pass --allow-root if you really mean it")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !interactive(g) {
				return cmd.Help()
			}
			s, err := openSession("menu")
			if err != nil {
				return err
			}
			return tuiResult(tui.Run(tuiDeps(s, g)))
		},
	}
	root.SetVersionTemplate(version.Short() + "\n")
	root.Flags().BoolP("version", "v", false, "print the version and exit")

	pf := root.PersistentFlags()
	pf.BoolVarP(&g.DryRun, "dry-run", "n", false, "show what would happen; change nothing")
	pf.BoolVarP(&g.Yes, "yes", "y", false, "do not ask for confirmation")
	pf.BoolVar(&g.JSON, "json", false, "machine-readable JSON output")
	pf.BoolVar(&g.NoColor, "no-color", false, "disable colours (NO_COLOR is honoured too)")
	pf.BoolVar(&g.Debug, "debug", false, "verbose logging")
	pf.BoolVar(&g.AllowRoot, "allow-root", false, "allow running as root/Administrator")
	pf.BoolVar(&g.Plain, "plain", false, "plain text output instead of the interactive screens")

	titles := map[string]string{"main": "Commands:", "info": "Info & settings:"}
	add := func(group string, cs ...*cobra.Command) {
		if !root.ContainsGroup(group) {
			root.AddGroup(&cobra.Group{ID: group, Title: titles[group]})
		}
		for _, c := range cs {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	add("main", newCleanCmd(g), newAnalyzeCmd(g))
	root.AddCommand(newExecPlanCmd())
	add("info", newTargetsCmd(g), newVersionCmd(g), newDoctorCmd(g))
	root.SetHelpCommandGroupID("info")
	root.SetCompletionCommandGroupID("info")
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	g := &globals{vt: termcap.EnableVT(os.Stderr)}
	termcap.EnableVT(os.Stdout)
	root := newRoot(g)
	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			fmt.Fprintln(os.Stderr, "lester:", ee.err)
			return ee.code
		}
		fmt.Fprintln(os.Stderr, "lester:", err)
		fmt.Fprintln(os.Stderr, "Run 'lester --help' for usage.")
		return ExitUsage
	}
	return ExitOK
}
