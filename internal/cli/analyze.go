package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/fazledyn/lester/internal/analyzer"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/tui"
	"github.com/fazledyn/lester/internal/units"
	"github.com/spf13/cobra"
)

type analyzeFlags struct {
	depth       int
	top         int
	files       int
	crossMounts bool
}

func newAnalyzeCmd(g *globals) *cobra.Command {
	f := &analyzeFlags{}
	cmd := &cobra.Command{
		Use:   "analyze [path]",
		Short: "Show what is using disk space under a folder",
		Long: `Measure a folder (your home folder by default) and list what takes the most
space, largest first, plus the largest individual files.

Symlinks are never followed and other drives/mounts are not entered unless
--cross-mounts is given. Heavy folders such as node_modules and .git are
measured but not expanded.`,
		Example: `  lester analyze                       your home folder
  lester analyze ~/Library --depth 2   two levels deep
  lester analyze / --files 25          whole disk (run elevated to read everything)
  lester analyze . --json              machine-readable tree`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			info := platform.Detect()
			path := info.Home
			if len(args) == 1 {
				path = info.ExpandHome(args[0])
			}
			return runAnalyze(cmd, g, f, info, path)
		},
	}
	fl := cmd.Flags()
	fl.IntVar(&f.depth, "depth", 1, "how many folder levels to list")
	fl.IntVar(&f.top, "top", 20, "entries to list per folder (0 = all)")
	fl.IntVar(&f.files, "files", 10, "how many of the largest files to list")
	fl.BoolVar(&f.crossMounts, "cross-mounts", false, "also measure other drives/file systems mounted inside")
	return cmd
}

type analyzeReport struct {
	Path      string               `json:"path"`
	DiskTotal int64                `json:"disk_total,omitempty"`
	DiskFree  int64                `json:"disk_free,omitempty"`
	ElapsedMS int64                `json:"elapsed_ms"`
	Tree      *analyzer.Node       `json:"tree"`
	TopFiles  []analyzer.FileEntry `json:"largest_files"`
}

func runAnalyze(cmd *cobra.Command, g *globals, f *analyzeFlags, info *platform.Info, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return exitWith(ExitUsage, "%v", err)
	}
	if fi, err := os.Stat(abs); err != nil {
		return exitWith(ExitUsage, "%v", err)
	} else if !fi.IsDir() {
		return exitWith(ExitUsage, "%s is not a folder", abs)
	}
	// The scan never follows links, so start from the real folder: on macOS
	// /tmp and /var are links to /private/...
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	if interactive(g) {
		s, err := openSession("analyze")
		if err != nil {
			return err
		}
		d := tuiDeps(s, g)
		if f.files > 0 {
			d.TopFiles = max(d.TopFiles, f.files)
		}
		return tuiResult(tui.RunAnalyze(d, abs))
	}
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	showProgress := !g.JSON && g.vt && isTerminal(os.Stderr)
	opt := analyzer.Options{CrossMounts: f.crossMounts, TopFiles: max(f.files, 1)}
	if showProgress {
		opt.Progress = func(p analyzer.Progress) {
			fmt.Fprintf(errOut, "\r\033[KScanning %s files, %s  %s", commas(p.Files), units.Bytes(p.Bytes), trunc(p.Current, 60))
		}
	}
	res, err := analyzer.Scan(ctx, abs, opt)
	if showProgress {
		fmt.Fprint(errOut, "\r\033[K")
	}
	if err != nil && res == nil {
		return exitWith(ExitError, "%v", err)
	}
	interrupted := err != nil
	if f.files == 0 {
		res.TopFiles = nil
	}

	rep := analyzeReport{Path: abs, ElapsedMS: res.Elapsed.Milliseconds(), Tree: res.Root.Prune(f.depth, f.top), TopFiles: res.TopFiles}
	rep.DiskTotal, rep.DiskFree, _ = analyzer.DiskUsage(abs)
	if g.JSON {
		if err := writeJSON(out, rep); err != nil || !interrupted {
			return err
		}
		return exitWith(ExitAborted, "interrupted: totals are partial")
	}

	r := res.Root
	fmt.Fprintf(out, "%s\n", abs)
	fmt.Fprintf(out, "%s in %s files, scanned in %.1fs", units.Bytes(r.Size), commas(r.Files), res.Elapsed.Seconds())
	if rep.DiskTotal > 0 {
		fmt.Fprintf(out, "  ·  disk: %s used of %s (%s free)", units.Bytes(rep.DiskTotal-rep.DiskFree), units.Bytes(rep.DiskTotal), units.Bytes(rep.DiskFree))
	}
	fmt.Fprintln(out)
	if interrupted {
		fmt.Fprintln(out, "Interrupted: totals are partial.")
	}
	if info.IsWindowsDrive(abs) {
		fmt.Fprintln(out, "Note: this is a Windows drive seen from WSL. Scanning it is slow, and Lester will not delete here;\nrun lester.exe on Windows to clean it.")
	}
	fmt.Fprintln(out)
	printTree(out, r, r.Size, f.depth, f.top, "")

	if len(res.TopFiles) > 0 {
		fmt.Fprintf(out, "\nLargest files\n")
		for _, fe := range res.TopFiles {
			rel, err := filepath.Rel(abs, fe.Path)
			if err != nil {
				rel = fe.Path
			}
			fmt.Fprintf(out, "  %10s  %s\n", units.Bytes(fe.Size), rel)
		}
	}
	if r.Errors > 0 {
		hint := ""
		if !info.IsElevated {
			hint = " (some folders need administrator rights or, on macOS, Full Disk Access)"
		}
		fmt.Fprintf(out, "\nNote: %s item(s) could not be read%s.\n", commas(r.Errors), hint)
	}
	if interrupted {
		return exitWith(ExitAborted, "interrupted")
	}
	return nil
}

func printTree(w io.Writer, n *analyzer.Node, total int64, depth, top int, indent string) {
	if depth <= 0 {
		return
	}
	var restSize, restCount int64
	for i, c := range n.Children {
		if top > 0 && i >= top {
			restSize += c.Size
			restCount++
			continue
		}
		name := c.Name
		var tags []string
		switch {
		case c.Link:
			name += " ->"
			tags = append(tags, "link, not followed")
		case c.OtherFS:
			name += "/"
			tags = append(tags, "other drive, not scanned")
		case c.IsDir:
			name += "/"
		}
		if c.Folded {
			tags = append(tags, "folded")
		}
		if c.Errors > 0 && c.IsDir {
			tags = append(tags, fmt.Sprintf("%s unreadable", commas(c.Errors)))
		}
		tag := ""
		if len(tags) > 0 {
			tag = "  (" + strings.Join(tags, ", ") + ")"
		}
		fmt.Fprintf(w, "  %10s %5.1f%%  %s  %s%s%s\n", units.Bytes(c.Size), pct(c.Size, total), bar(c.Size, total, 20), indent, name, tag)
		if c.IsDir && !c.Folded {
			printTree(w, c, total, depth-1, top, indent+"  ")
		}
	}
	if restCount > 0 {
		fmt.Fprintf(w, "  %10s %5.1f%%  %s  %s… %d more\n", units.Bytes(restSize), pct(restSize, total), bar(restSize, total, 20), indent, restCount)
	}
}

func pct(n, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return 100 * float64(n) / float64(total)
}

func bar(n, total int64, width int) string {
	full := 0
	if total > 0 {
		full = int(float64(width)*float64(n)/float64(total) + 0.5)
	}
	full = min(max(full, 0), width)
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return strings.Repeat("#", full) + strings.Repeat(".", width-full)
	}
	return strings.Repeat("█", full) + strings.Repeat("░", width-full)
}

func commas(n int64) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + commas(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
