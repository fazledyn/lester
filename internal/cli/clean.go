package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/tui"
	"github.com/fazledyn/lester/internal/units"
	"github.com/spf13/cobra"
)

type cleanFlags struct {
	only       []string
	categories []string
	allSafe    bool
	aggressive bool
	extreme    bool
	noElevate  bool
}

func newCleanCmd(g *globals) *cobra.Command {
	f := &cleanFlags{}
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Find and remove caches, logs, trash and other reclaimable files",
		Long: `Scan this machine for reclaimable space, show what was found, and delete the
selected items after you confirm.

Items are rated safe (selected by default), moderate (costs a re-download or
rebuild; selected with --aggressive), advanced (system-level; only with --only)
or extreme (Docker's whole build cache, stopped containers and their logs;
selected with --extreme). Extreme items are always confirmed a second time,
listing what goes; with --yes they are cleaned only if --extreme is given too.
Items marked "admin" need administrator rights and are never selected by default.
Deletion is permanent: use --dry-run first if in doubt.`,
		Example: `  lester clean --dry-run                   preview, delete nothing
  lester clean                             scan, review, confirm, clean
  lester clean --all-safe --yes            clean every safe item without asking
  lester clean --aggressive                also select moderate items
  lester clean --extreme                   also select extreme items (Docker), confirmed separately
  lester clean --only dev.npm,dev.pip      clean just these (see 'lester targets')
  lester clean --category browsers --json  machine-readable output`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runClean(cmd, g, f) },
	}
	fl := cmd.Flags()
	fl.StringSliceVar(&f.only, "only", nil, "clean only these target IDs (comma-separated)")
	fl.StringSliceVar(&f.categories, "category", nil, "limit to categories: "+categoryList())
	fl.BoolVar(&f.allSafe, "all-safe", false, "select every safe item (the default selection), for scripts")
	fl.BoolVar(&f.aggressive, "aggressive", false, "also select moderate items (Gradle, Maven, Cargo, Go modules, ...)")
	fl.BoolVar(&f.extreme, "extreme", false, "also select extreme items: all Docker build cache, stopped containers and their logs")
	fl.BoolVar(&f.noElevate, "no-elevate", false, "never include items that need administrator rights")
	return cmd
}

func categoryList() string {
	var s []string
	for _, c := range catalog.Categories {
		s = append(s, string(c.ID))
	}
	return strings.Join(s, ", ")
}

func runClean(cmd *cobra.Command, g *globals, f *cleanFlags) error {
	out := cmd.OutOrStdout()
	errOut := cmd.ErrOrStderr()
	if err := validateCleanFlags(f); err != nil {
		return err
	}
	s, err := openSession("clean")
	if err != nil {
		return err
	}
	if interactive(g) {
		d := tuiDeps(s, g)
		d.Aggressive = f.aggressive || d.Aggressive
		d.Extreme = f.extreme
		d.Only, d.NoElevate = f.only, f.noElevate
		d.Targets = s.targets()
		if len(f.only) > 0 {
			d.Targets = filterTargets(d.Targets, func(t *catalog.Target) bool { return contains(f.only, t.ID) })
		}
		if len(f.categories) > 0 {
			d.Targets = filterTargets(d.Targets, func(t *catalog.Target) bool { return contains(f.categories, string(t.Category)) })
		}
		return tuiResult(tui.RunClean(d))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	eng := cleaner.New(s.info, s.guard, s.log)
	eng.Aggressive = f.aggressive || s.cfg.PreselectModerate()
	eng.Extreme = f.extreme

	targets := s.targets()
	if !f.noElevate {
		eng.Elevate = elevator(s, cmd.ErrOrStderr())
	}
	if len(f.only) > 0 {
		targets = filterTargets(targets, func(t *catalog.Target) bool { return contains(f.only, t.ID) })
	}
	if len(f.categories) > 0 {
		targets = filterTargets(targets, func(t *catalog.Target) bool { return contains(f.categories, string(t.Category)) })
	}

	showProgress := !g.JSON && g.vt && isTerminal(os.Stderr)
	done := 0
	results := eng.Scan(ctx, targets, func(ev cleaner.Event) {
		done++
		if showProgress {
			fmt.Fprintf(errOut, "\r\033[KScanning %d/%d  %s", done, len(targets), ev.Name)
		}
	})
	if showProgress {
		fmt.Fprint(errOut, "\r\033[K")
	}
	if ctx.Err() != nil {
		return exitWith(ExitAborted, "interrupted")
	}
	cleaner.ApplySelection(results, f.only, f.noElevate, s.info.IsElevated)

	sel, selBytes := selectedTotals(results)
	if !g.JSON {
		printResults(out, results)
		fmt.Fprintf(out, "\nSelected: %d item(s), %s\n", len(sel), sizeText(selBytes, anyUpTo(results)))
	}
	if len(sel) == 0 {
		if g.JSON {
			return writeJSON(out, cleanReport{Results: results, DryRun: g.DryRun, Log: s.log.Path()})
		}
		fmt.Fprintln(out, "Nothing selected. Use --aggressive or --only <id> to choose more (IDs: lester targets).")
		return nil
	}

	if !g.DryRun && !g.Yes {
		if !isTerminal(os.Stdin) || g.JSON {
			return exitWith(ExitAborted, "not confirmed: pass --yes to clean without a prompt, or --dry-run to preview")
		}
		if !confirm(ctx, out, os.Stdin, fmt.Sprintf("Permanently delete %d item(s), %s? [y/N] ", len(sel), sizeText(selBytes, anyUpTo(results)))) {
			fmt.Fprintln(out, "\nCancelled. Nothing was deleted.")
			return exitWith(ExitAborted, "cancelled")
		}
	}
	if ext := cleaner.Extreme(results); len(ext) > 0 && !g.DryRun {
		if err := confirmExtreme(ctx, out, os.Stdin, ext, g.Yes, f.extreme); err != nil {
			return err
		}
		eng.ExtremeConfirmed = true
	}

	outcomes := eng.Clean(ctx, results, g.DryRun, func(ev cleaner.Event) {
		if showProgress {
			fmt.Fprintf(errOut, "\r\033[KCleaning  %s", ev.Name)
		}
	})
	if showProgress {
		fmt.Fprint(errOut, "\r\033[K")
	}
	rep := cleanReport{Results: results, Outcomes: outcomes, DryRun: g.DryRun, Log: s.log.Path()}
	failed := false
	for _, o := range outcomes {
		if o.Freed > 0 {
			rep.Freed += o.Freed
		}
		failed = failed || o.Status == "FAILED"
	}
	if g.JSON {
		if err := writeJSON(out, rep); err != nil {
			return err
		}
	} else {
		printOutcomes(out, rep)
		if s.info.IsWSL && !g.DryRun && rep.Freed > 0 {
			distro := s.info.WSLDistro
			if distro == "" {
				distro = "<distro>"
			}
			fmt.Fprintf(out, "\n"+catalog.WSLHint+"\n", distro)
		}
	}
	if ctx.Err() != nil {
		return exitWith(ExitAborted, "interrupted: stopped after the current file; the results above are what was done")
	}
	if failed {
		return &exitError{code: ExitPartial, err: fmt.Errorf("some items could not be cleaned (see above)")}
	}
	return nil
}

func validateCleanFlags(f *cleanFlags) error {
	for _, id := range f.only {
		if catalog.ByID(id) == nil {
			return exitWith(ExitUsage, "unknown target %q (see 'lester targets')", id)
		}
	}
	for _, c := range f.categories {
		ok := false
		for _, x := range catalog.Categories {
			ok = ok || string(x.ID) == c
		}
		if !ok {
			return exitWith(ExitUsage, "unknown category %q (one of: %s)", c, categoryList())
		}
	}
	return nil
}

// sizeText formats a total, marking upper-bound estimates.
func sizeText(n int64, upTo bool) string {
	if upTo && n > 0 {
		return "up to " + bytesOrUnknown(n)
	}
	return bytesOrUnknown(n)
}

func anyUpTo(results []*cleaner.Result) bool {
	for _, r := range results {
		if r.Selected && r.UpTo && r.Bytes > 0 {
			return true
		}
	}
	return false
}

func selectedTotals(results []*cleaner.Result) ([]*cleaner.Result, int64) {
	var sel []*cleaner.Result
	var total int64
	unknown := false
	for _, r := range results {
		if r.Selected {
			sel = append(sel, r)
			if r.Bytes < 0 {
				unknown = true
			} else {
				total += r.Bytes
			}
		}
	}
	if unknown && total == 0 {
		total = -1
	}
	return sel, total
}

func printResults(w io.Writer, results []*cleaner.Result) {
	if len(results) == 0 {
		fmt.Fprintln(w, "Nothing to clean was found.")
		return
	}
	cat := ""
	for _, r := range results {
		if r.Category != cat {
			cat = r.Category
			fmt.Fprintf(w, "\n%s\n", catalog.Category(cat).Title())
		}
		mark := "[ ]"
		if r.Selected {
			mark = "[x]"
		}
		if r.Hint {
			mark = " i "
		}
		var tags []string
		if r.Risk != catalog.Safe && !r.Hint {
			tags = append(tags, r.Risk.String())
		}
		if r.Root {
			tags = append(tags, "admin")
		}
		if len(r.Running) > 0 {
			tags = append(tags, "running: "+strings.Join(r.Running, ","))
		}
		if r.Partial {
			tags = append(tags, "partly unreadable")
		}
		size := bytesOrUnknown(r.Bytes)
		if r.UpTo && r.Bytes > 0 {
			size = "<= " + size
		}
		if r.Err != "" {
			size = "-"
			tags = append(tags, "error: "+r.Err)
		}
		fmt.Fprintf(w, "  %s %-30s %-40s %10s  %s\n", mark, r.ID, trunc(r.Name, 40), size, strings.Join(tags, ", "))
		printItems(w, r.Items, 5, "        ")
	}
}

// confirmExtreme is the separate confirmation for Extreme items: with
// --yes they need --extreme as well; otherwise the user sees every item
// and must answer y.
func confirmExtreme(ctx context.Context, out io.Writer, in io.Reader, ext []*cleaner.Result, yes, extremeFlag bool) error {
	if yes {
		if !extremeFlag {
			return exitWith(ExitAborted, "extreme items are selected (%s): add --extreme to clean them with --yes, or run without --yes to confirm them", strings.Join(resultIDs(ext), ", "))
		}
		return nil
	}
	printExtreme(out, ext)
	if !confirm(ctx, out, in, "Remove everything listed above? This cannot be undone. [y/N] ") {
		fmt.Fprintln(out, "\nCancelled. Nothing was deleted.")
		return exitWith(ExitAborted, "cancelled")
	}
	return nil
}

// printExtreme lists everything the selected Extreme items remove, for the
// second confirmation.
func printExtreme(w io.Writer, ext []*cleaner.Result) {
	fmt.Fprintln(w, "\nExtreme cleanup: these are removed for good, not just caches.")
	for _, r := range ext {
		fmt.Fprintf(w, "\n  %s  %s\n  %s\n", r.Name, bytesOrUnknown(r.Bytes), r.Target.Help)
		printItems(w, r.Items, 0, "    - ")
	}
	fmt.Fprintln(w)
}

// printItems prints a result's items, at most limit of them (0: all).
func printItems(w io.Writer, items []catalog.Item, limit int, indent string) {
	for i, it := range items {
		if limit > 0 && i == limit {
			fmt.Fprintf(w, "%s... and %d more\n", indent, len(items)-limit)
			return
		}
		fmt.Fprintf(w, "%s%s\n", indent, it.Label)
	}
}

func resultIDs(rs []*cleaner.Result) []string {
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	return ids
}

func printOutcomes(w io.Writer, rep cleanReport) {
	verb := "Freed"
	if rep.DryRun {
		verb = "Would free"
		fmt.Fprintln(w, "\nDry run: nothing was deleted.")
	}
	fmt.Fprintln(w)
	for _, o := range rep.Outcomes {
		fmt.Fprintf(w, "  %-8s %-30s %10s\n", o.Status, o.ID, bytesOrUnknown(o.Freed))
		for i, e := range o.Errors {
			if i == 3 {
				fmt.Fprintf(w, "           ... and %d more (see the log)\n", len(o.Errors)-3)
				break
			}
			fmt.Fprintf(w, "           %s\n", e)
		}
	}
	freed := units.Bytes(rep.Freed)
	if rep.DryRun && anyUpTo(rep.Results) {
		freed = "up to " + freed
	}
	fmt.Fprintf(w, "\n%s: %s\n", verb, freed)
	if rep.Log != "" {
		fmt.Fprintf(w, "Log: %s\n", rep.Log)
	}
}

type cleanReport struct {
	Results  []*cleaner.Result `json:"results"`
	Outcomes []cleaner.Outcome `json:"outcomes,omitempty"`
	Freed    int64             `json:"freed"`
	DryRun   bool              `json:"dry_run"`
	Log      string            `json:"log,omitempty"`
}

// confirm asks a yes/no question. ctrl+c (ctx cancelled) counts as no:
// the signal handler would otherwise swallow it while the read blocks.
func confirm(ctx context.Context, w io.Writer, r io.Reader, prompt string) bool {
	fmt.Fprint(w, prompt)
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(r).ReadString('\n')
		answer <- line
	}()
	select {
	case <-ctx.Done():
		return false
	case line := <-answer:
		a := strings.ToLower(strings.TrimSpace(line))
		return a == "y" || a == "yes"
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func bytesOrUnknown(n int64) string {
	if n < 0 {
		return "unknown"
	}
	return units.Bytes(n)
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func filterTargets(ts []*catalog.Target, keep func(*catalog.Target) bool) []*catalog.Target {
	var out []*catalog.Target
	for _, t := range ts {
		if keep(t) {
			out = append(out, t)
		}
	}
	return out
}

// elevator returns the engine hook that runs admin-only targets in an
// elevated copy of Lester: one sudo password or UAC prompt per run.
func elevator(s *session, w io.Writer) func(context.Context, []string, bool) ([]cleaner.Outcome, error) {
	return func(ctx context.Context, ids []string, dry bool) ([]cleaner.Outcome, error) {
		if !s.info.CanElevate {
			return nil, fmt.Errorf("cannot get administrator rights here (no sudo); run as root with --allow-root")
		}
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		files, err := elevate.WritePlan(s.dirs.State, elevate.Plan{
			RunID: s.runID(), IDs: ids, DryRun: dry, UserHome: s.info.Home, Settings: s.elevSettings(),
		})
		if err != nil {
			return nil, fmt.Errorf("preparing elevation: %w", err)
		}
		defer files.Cleanup()

		how := "sudo may ask for your password."
		if s.info.OS == "windows" {
			how = "Windows will ask for permission."
		}
		fmt.Fprintf(w, "\r\033[K%d item(s) need administrator rights: %s\n", len(ids), how)
		got, err := elevate.Collect(files, elevate.Launch(ctx, exe, files, isTerminal(os.Stdin)), s.log)
		if err != nil {
			return nil, err
		}
		outs := make([]cleaner.Outcome, len(got))
		for i, o := range got {
			outs[i] = cleaner.Outcome(o)
		}
		return outs, nil
	}
}
