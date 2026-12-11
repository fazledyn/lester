// Package elevate runs the cleanup items that need administrator rights in
// a second, elevated copy of Lester (PLAN.md §9).
//
// The unprivileged side writes a Plan (catalog IDs only, never paths or
// commands) to a private file, then starts `lester __exec-plan` through
// sudo (Unix) or a UAC prompt (Windows). The elevated side checks the plan
// file, re-scans those targets itself, cleans them through the same safety
// engine, and writes the outcomes to a result file the parent created.
package elevate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/fazledyn/lester/internal/oplog"
)

// HiddenCommand is the internal subcommand the elevated copy runs.
const HiddenCommand = "__exec-plan"

// FormatVersion guards against parent/child version skew.
const FormatVersion = 1

// Plan is what the elevated copy is allowed to do.
type Plan struct {
	Format   int       `json:"format"`
	RunID    string    `json:"run_id"`
	IDs      []string  `json:"ids"`
	DryRun   bool      `json:"dry_run"`
	UserHome string    `json:"user_home"`
	Created  time.Time `json:"created"`
	// Settings carries the user's config and whitelist, so the elevated
	// copy never reads files from the user's folders as root.
	Settings Settings `json:"settings"`
}

// Settings is the part of the user's configuration the helper needs.
type Settings struct {
	LogAgeDays      int      `json:"log_age_days"`
	TmpAgeDays      int      `json:"tmp_age_days"`
	DisabledTargets []string `json:"disabled_targets,omitempty"`
	Whitelist       []string `json:"whitelist,omitempty"` // patterns as written
}

// Outcome mirrors cleaner.Outcome (kept separate to avoid an import cycle).
type Outcome struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Freed  int64    `json:"freed"`
	Errors []string `json:"errors,omitempty"`
}

// Result is written by the elevated copy.
type Result struct {
	Format   int       `json:"format"`
	RunID    string    `json:"run_id"`
	Outcomes []Outcome `json:"outcomes"`
	Error    string    `json:"error,omitempty"`
	Log      []string  `json:"log,omitempty"` // operation-log lines for the parent to append
}

// MaxPlanAge rejects stale plan files.
const MaxPlanAge = 10 * time.Minute

// Files are the plan and result paths for one elevation.
type Files struct{ Dir, RunID, Plan, Result string }

var runIDPattern = regexp.MustCompile(`^[0-9a-f]{6,32}$`)

func planName(runID string) string   { return "elevate-" + runID + ".plan.json" }
func resultName(runID string) string { return "elevate-" + runID + ".result.json" }

// WritePlan creates the plan file (0600) and an empty, user-owned result
// file in dir, so the elevated copy never has to create files itself.
func WritePlan(dir string, p Plan) (Files, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Files{}, err
	}
	if !runIDPattern.MatchString(p.RunID) {
		return Files{}, fmt.Errorf("bad run id %q", p.RunID)
	}
	p.Format = FormatVersion
	p.Created = time.Now()
	b, err := json.Marshal(p)
	if err != nil {
		return Files{}, err
	}
	f := Files{
		Dir: dir, RunID: p.RunID,
		Plan:   filepath.Join(dir, planName(p.RunID)),
		Result: filepath.Join(dir, resultName(p.RunID)),
	}
	if err := writeExclusive(f.Plan, b, 0o600); err != nil {
		return Files{}, err
	}
	if err := writeExclusive(f.Result, nil, 0o600); err != nil {
		f.Cleanup()
		return Files{}, err
	}
	return f, nil
}

func writeExclusive(path string, b []byte, mode fs.FileMode) error {
	_ = removeFile(path) // stale file from a crashed run with the same ID
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := fh.Write(b); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

// Cleanup removes both files.
func (f Files) Cleanup() {
	_ = removeFile(f.Plan)
	_ = removeFile(f.Result)
}

// ReadResult loads what the elevated copy wrote.
func ReadResult(path string) (Result, error) {
	var r Result
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if len(b) == 0 {
		return r, errors.New("the elevated helper wrote no result")
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("result: %w", err)
	}
	return r, nil
}

// Collect reads the helper's outcomes after it ran. launchErr is the error
// from starting it (sudo/UAC); it only matters if no result was written.
// The helper's operation-log lines are appended to log.
func Collect(f Files, launchErr error, log *oplog.Log) ([]Outcome, error) {
	res, readErr := ReadResult(f.Result)
	if readErr == nil {
		log.Append(res.Log)
	}
	switch {
	case launchErr != nil && readErr != nil:
		return nil, launchErr
	case readErr != nil:
		return nil, readErr
	case res.Error != "":
		return nil, fmt.Errorf("elevated helper: %s", res.Error)
	}
	return res.Outcomes, nil
}
