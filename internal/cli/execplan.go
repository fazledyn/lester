package cli

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/fazledyn/lester/internal/safety"
	"github.com/spf13/cobra"
)

// newExecPlanCmd is the hidden command the elevated copy of Lester runs.
// It trusts nothing from the unprivileged side except a list of catalog IDs
// and the user's settings, and it reads and writes no files other than the
// plan and result (see elevate.Helper).
func newExecPlanCmd() *cobra.Command {
	var dir, runID string
	cmd := &cobra.Command{
		Use:         elevate.HiddenCommand,
		Hidden:      true,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"allowRoot": "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if dir == "" || runID == "" {
				return exitWith(ExitUsage, "internal command; not for direct use")
			}
			info := platform.Detect()
			if !info.IsElevated {
				return exitWith(ExitError, "must run with administrator rights")
			}
			// Nothing is written unless the folder and files pass every check.
			h, err := elevate.OpenHelper(dir, runID)
			if err != nil {
				return exitWith(ExitError, "%v", err)
			}
			defer h.Close()
			res, err := execPlan(info, h)
			if err != nil {
				res.Error = err.Error()
			}
			if werr := h.WriteResult(res); werr != nil {
				return exitWith(ExitError, "writing result: %v", werr)
			}
			if err != nil {
				return exitWith(ExitError, "%v", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "")
	cmd.Flags().StringVar(&runID, "run", "", "")
	return cmd
}

func execPlan(info *platform.Info, h *elevate.Helper) (res elevate.Result, err error) {
	plan, err := h.ReadPlan()
	if err != nil {
		return res, err
	}
	res.RunID = plan.RunID
	// On Windows the elevated account can differ from the user's (UAC
	// over-the-shoulder credentials): act on the requesting user's folders.
	if info.OS == "windows" && filepath.IsAbs(plan.UserHome) {
		info.Home = filepath.Clean(plan.UserHome)
	}
	wl, err := safety.WhitelistFromPatterns(info, plan.Settings.Whitelist)
	if err != nil {
		return res, err
	}
	guard := safety.New(info, wl)
	log := oplog.Memory("clean", plan.RunID) // lines go back in the result
	defer func() { res.Log = log.Lines() }()

	// Only admin targets that exist on this machine may run here. Ages are
	// clamped so a plan cannot make root delete brand-new files of others.
	ts := catalog.For(info, plan.Settings.DisabledTargets)
	catalog.Settings{LogAgeDays: max(plan.Settings.LogAgeDays, 1), TmpAgeDays: max(plan.Settings.TmpAgeDays, 1)}.Apply(ts)
	allowed := map[string]*catalog.Target{}
	for _, t := range ts {
		if t.Root && !t.Hint {
			allowed[t.ID] = t
		}
	}
	var targets []*catalog.Target
	for _, id := range plan.IDs {
		if t, ok := allowed[id]; ok {
			targets = append(targets, t)
		} else {
			res.Outcomes = append(res.Outcomes, elevate.Outcome{ID: id, Name: id, Status: string(oplog.Skipped),
				Errors: []string{"not an administrator target on this machine"}})
		}
	}
	if len(targets) == 0 && len(plan.IDs) == 0 {
		return res, errors.New("empty plan")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	eng := cleaner.New(info, guard, log)
	results := eng.Scan(ctx, targets, nil)
	found := map[string]bool{}
	for _, r := range results {
		r.Selected = r.Err == ""
		found[r.ID] = true
	}
	for _, t := range targets {
		if !found[t.ID] {
			res.Outcomes = append(res.Outcomes, elevate.Outcome{ID: t.ID, Name: t.Name, Status: string(oplog.Skipped),
				Errors: []string{"nothing to clean"}})
		}
	}
	for _, r := range results {
		if r.Err != "" {
			res.Outcomes = append(res.Outcomes, elevate.Outcome{ID: r.ID, Name: r.Name, Status: string(oplog.Failed), Errors: []string{r.Err}})
		}
	}
	for _, o := range eng.Clean(ctx, results, plan.DryRun, nil) {
		res.Outcomes = append(res.Outcomes, elevate.Outcome(o))
	}
	return res, nil
}
