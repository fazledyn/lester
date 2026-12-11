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
	"time"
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
}

// MaxPlanAge rejects stale plan files.
const MaxPlanAge = 10 * time.Minute

// Files are the plan and result paths for one elevation.
type Files struct{ Plan, Result string }

// WritePlan creates the plan file (0600) and an empty, user-owned result
// file in dir, so the elevated copy never has to create files itself.
func WritePlan(dir string, p Plan) (Files, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Files{}, err
	}
	p.Format = FormatVersion
	p.Created = time.Now()
	b, err := json.Marshal(p)
	if err != nil {
		return Files{}, err
	}
	f := Files{
		Plan:   filepath.Join(dir, "elevate-"+p.RunID+".plan.json"),
		Result: filepath.Join(dir, "elevate-"+p.RunID+".result.json"),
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

// ReadPlan loads and checks a plan file on the elevated side.
func ReadPlan(path string) (Plan, error) {
	var p Plan
	fi, err := os.Lstat(path)
	if err != nil {
		return p, err
	}
	if !fi.Mode().IsRegular() {
		return p, errors.New("plan is not a regular file")
	}
	if err := checkOwner(path, fi); err != nil {
		return p, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("plan: %w", err)
	}
	if p.Format != FormatVersion {
		return p, fmt.Errorf("plan format %d, expected %d (mixed Lester versions?)", p.Format, FormatVersion)
	}
	if age := time.Since(p.Created); age > MaxPlanAge || age < -time.Minute {
		return p, errors.New("plan is stale")
	}
	return p, nil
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

// WriteResult fills the result file the parent pre-created. It refuses to
// follow links or create files.
func WriteResult(path string, r Result) error {
	r.Format = FormatVersion
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("result is not a regular file")
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err := fh.Write(b); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

// Collect reads the helper's outcomes after it ran. launchErr is the error
// from starting it (sudo/UAC); it only matters if no result was written.
func Collect(f Files, launchErr error) ([]Outcome, error) {
	res, readErr := ReadResult(f.Result)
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
