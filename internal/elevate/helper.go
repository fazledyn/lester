package elevate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Helper is the elevated side's access to the plan and result files. It
// runs with administrator rights inside a folder the user controls, so it
// trusts nothing about that folder:
//
//   - the folder must be a real directory owned by the invoking user and
//     not writable by others (Unix);
//   - files are reached through a handle on that folder (os.Root), opened
//     and then checked by identity, so a link or junction swapped in at any
//     moment is refused;
//   - files must be regular, have exactly one link (a hardlink to a system
//     file is refused) and belong to the invoking user;
//   - nothing is written until those checks pass.
type Helper struct {
	runID string
	root  *os.Root
}

// OpenHelper checks dir and opens it for the elevated side.
func OpenHelper(dir, runID string) (*Helper, error) {
	if !runIDPattern.MatchString(runID) {
		return nil, fmt.Errorf("bad run id %q", runID)
	}
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil, fmt.Errorf("state folder %q must be an absolute, clean path", dir)
	}
	before, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, fmt.Errorf("%s is not a directory (links are refused)", dir)
	}
	if err := checkDirOwner(dir, before); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if now, err := root.Stat("."); err != nil || !os.SameFile(now, before) {
		root.Close()
		return nil, fmt.Errorf("%s changed while being opened", dir)
	}
	return &Helper{runID: runID, root: root}, nil
}

// Close releases the folder handle.
func (h *Helper) Close() error { return h.root.Close() }

// open opens name in the folder and verifies it is the regular,
// single-link, user-owned file that was examined.
func (h *Helper) open(name string, flag int) (*os.File, error) {
	before, err := h.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := h.root.OpenFile(name, flag, 0)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err == nil && !os.SameFile(before, after) {
		err = fmt.Errorf("%s changed while being opened", name)
	}
	if err == nil {
		err = checkFile(f, after)
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return f, nil
}

// ReadPlan loads and checks the plan.
func (h *Helper) ReadPlan() (Plan, error) {
	var p Plan
	f, err := h.open(planName(h.runID), os.O_RDONLY)
	if err != nil {
		return p, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("plan: %w", err)
	}
	if p.Format != FormatVersion {
		return p, fmt.Errorf("plan format %d, expected %d (mixed Lester versions?)", p.Format, FormatVersion)
	}
	if p.RunID != h.runID {
		return p, errors.New("plan is for a different run")
	}
	if age := time.Since(p.Created); age > MaxPlanAge || age < -time.Minute {
		return p, errors.New("plan is stale")
	}
	return p, nil
}

// WriteResult fills the result file the parent pre-created.
func (h *Helper) WriteResult(r Result) error {
	r.Format = FormatVersion
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := h.open(resultName(h.runID), os.O_WRONLY)
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
