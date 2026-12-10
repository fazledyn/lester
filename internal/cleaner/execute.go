package cleaner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/fsutil"
	"github.com/fazledyn/lester/internal/oplog"
)

// Outcome is the result of cleaning one target.
type Outcome struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Status string   `json:"status"` // REMOVED, DRYRUN, SKIPPED, FAILED
	Freed  int64    `json:"freed"`  // bytes; -1 unknown
	Errors []string `json:"errors,omitempty"`
}

// CommandTimeout bounds each native cleanup command.
var CommandTimeout = 15 * time.Minute

// ErrNeedsAdmin marks targets skipped for lack of elevation.
var ErrNeedsAdmin = errors.New("needs administrator rights")

// Clean cleans the selected results in order. progress may be nil.
func (e *Engine) Clean(ctx context.Context, results []*Result, dry bool, progress func(Event)) []Outcome {
	var outs []Outcome
	for _, r := range results {
		if !r.Selected {
			continue
		}
		if err := ctx.Err(); err != nil {
			break
		}
		o := e.cleanOne(ctx, r, dry)
		outs = append(outs, o)
		if progress != nil {
			progress(Event{ID: r.ID, Name: r.Name, Done: true, Bytes: o.Freed})
		}
	}
	return outs
}

func (e *Engine) cleanOne(ctx context.Context, r *Result, dry bool) Outcome {
	t := r.Target
	o := Outcome{ID: r.ID, Name: r.Name}
	finish := func(freed int64, errs []string) Outcome {
		o.Freed, o.Errors = freed, errs
		switch {
		case dry:
			o.Status = string(oplog.DryRun)
		case len(errs) > 0 && freed <= 0:
			o.Status = string(oplog.Failed)
		default:
			o.Status = string(oplog.Removed)
		}
		return o
	}
	switch {
	case t.Hint:
		o.Status, o.Errors = string(oplog.Skipped), []string{"information only"}
		return o
	case t.Root && !e.Info.IsElevated:
		o.Status = string(oplog.Skipped)
		o.Errors = []string{fmt.Sprintf("%v; run: sudo lester clean --allow-root --only %s", ErrNeedsAdmin, t.ID)}
		e.Log.Record(oplog.Skipped, "target:"+t.ID, -1, ErrNeedsAdmin.Error())
		return o
	case t.CmdOnly && !r.UsesCmd && t.Run == nil:
		o.Status, o.Errors = string(oplog.Skipped), []string{t.Cmd[0][0] + " is not installed"}
		return o
	}

	if t.Run != nil {
		freed, err := t.Run(ctx, e.env(t, dry, r.Candidates))
		e.Log.Record(statusFor(dry, err), "target:"+t.ID, freed, errString(err))
		return finish(freed, errList(err))
	}
	if r.UsesCmd {
		if dry {
			e.Log.Record(oplog.DryRun, "cmd: "+cmdString(t.Cmd), r.Bytes, "")
			return finish(r.Bytes, nil)
		}
		var errs []string
		for _, argv := range t.Cmd {
			cctx, cancel := context.WithTimeout(ctx, CommandTimeout)
			_, err := e.Exec(cctx, argv...)
			cancel()
			e.Log.Record(statusFor(false, err), "cmd: "+strings.Join(argv, " "), -1, errString(err))
			if err != nil {
				errs = append(errs, err.Error())
				break
			}
		}
		return finish(e.freedAfter(ctx, r), errs)
	}
	freed, errs := e.removeCandidates(ctx, t, r.Candidates, dry)
	return finish(freed, errs)
}

// removeCandidates deletes resolved paths through fsutil.SafeRemove.
func (e *Engine) removeCandidates(ctx context.Context, t *catalog.Target, cands []Candidate, dry bool) (int64, []string) {
	var freed int64
	var errs []string
	for _, c := range cands {
		res := fsutil.SafeRemove(ctx, e.Guard, c.Root, c.Path, fsutil.RemoveOpts{
			DryRun: dry, OlderThan: t.OlderThan, Log: e.Log,
		})
		freed += res.Freed
		if res.Status == string(oplog.Failed) || (res.Status == string(oplog.Skipped) && len(res.Errors) > 0 && res.Errors[0] != "does not exist") {
			errs = append(errs, res.Errors...)
		}
	}
	return freed, errs
}

// freedAfter re-measures a target after its command ran.
func (e *Engine) freedAfter(ctx context.Context, r *Result) int64 {
	if r.Bytes < 0 {
		return -1
	}
	after := &Result{Target: r.Target}
	after.Candidates = append([]Candidate(nil), r.Candidates...)
	for i := range after.Candidates {
		after.Candidates[i].Size = fsutil.Size{}
	}
	e.size(ctx, after)
	if after.Bytes < 0 || after.Bytes > r.Bytes {
		return 0
	}
	return r.Bytes - after.Bytes
}

func statusFor(dry bool, err error) oplog.Status {
	switch {
	case dry:
		return oplog.DryRun
	case err != nil:
		return oplog.Failed
	}
	return oplog.Removed
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func errList(err error) []string {
	if err == nil {
		return nil
	}
	return []string{err.Error()}
}

func cmdString(cmds [][]string) string {
	parts := make([]string, len(cmds))
	for i, c := range cmds {
		parts[i] = strings.Join(c, " ")
	}
	return strings.Join(parts, " && ")
}
