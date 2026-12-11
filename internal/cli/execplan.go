package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
	"github.com/fazledyn/lester/internal/config"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
	"github.com/spf13/cobra"
)

// newExecPlanCmd is the hidden command the elevated copy of Lester runs.
// It trusts nothing from the unprivileged side except a list of catalog IDs.
func newExecPlanCmd() *cobra.Command {
	var planPath, resultPath string
	cmd := &cobra.Command{
		Use:         elevate.HiddenCommand,
		Hidden:      true,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"allowRoot": "1"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if planPath == "" || resultPath == "" {
				return exitWith(ExitUsage, "internal command; not for direct use")
			}
			res, err := execPlan(planPath, resultPath)
			if err != nil {
				res.Error = err.Error()
			}
			if werr := elevate.WriteResult(resultPath, res); werr != nil {
				if err != nil {
					return exitWith(ExitError, "%v (and writing the result failed: %v)", err, werr)
				}
				return exitWith(ExitError, "writing result: %v", werr)
			}
			if err != nil {
				return exitWith(ExitError, "%v", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&planPath, "plan", "", "")
	cmd.Flags().StringVar(&resultPath, "result", "", "")
	return cmd
}

func execPlan(planPath, resultPath string) (elevate.Result, error) {
	var res elevate.Result
	info := platform.Detect()
	if !info.IsElevated {
		return res, errors.New("must run with administrator rights")
	}
	plan, err := elevate.ReadPlan(planPath)
	if err != nil {
		return res, err
	}
	res.RunID = plan.RunID
	// On Windows the elevated account can differ from the user's (UAC
	// over-the-shoulder credentials): act on the requesting user's folders.
	if info.OS == "windows" && plan.UserHome != "" {
		info.Home = plan.UserHome
	}
	// Plan and result must sit in that user's Lester state directory.
	state := filepath.Clean(info.Dirs().State)
	for _, p := range []string{planPath, resultPath} {
		if !strings.EqualFold(filepath.Dir(filepath.Clean(p)), state) {
			return res, fmt.Errorf("%s is not in %s", p, state)
		}
	}

	s, err := openSessionFor(info, "clean", plan.RunID)
	if err != nil {
		return res, err
	}
	defer elevate.ChownToInvoker(s.dirs.Config, filepath.Join(s.dirs.Config, config.FileName),
		s.dirs.State, filepath.Join(s.dirs.State, oplog.FileName))

	// Only admin targets that exist on this machine may run here.
	allowed := map[string]*catalog.Target{}
	for _, t := range s.targets() {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	eng := cleaner.New(s.info, s.guard, s.log)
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
