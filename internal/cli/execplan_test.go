package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/elevate"
	"github.com/fazledyn/lester/internal/oplog"
	"github.com/fazledyn/lester/internal/platform"
)

// TestExecPlanDryRun runs the elevated helper's logic end to end (plan
// file, checks, rescan, outcomes, log lines back to the parent) as a dry
// run. Nothing is deleted: without admin rights, dry-run admin items are
// only recorded.
func TestExecPlanDryRun(t *testing.T) {
	info := platform.Detect()
	if info.IsElevated {
		t.Skip("must not run elevated")
	}
	var id string
	for _, tg := range catalog.For(info, nil) {
		if tg.Root && !tg.Hint {
			id = tg.ID
			break
		}
	}
	if id == "" {
		t.Skip("no admin targets on this machine")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(dir, 0o700)
	files, err := elevate.WritePlan(dir, elevate.Plan{RunID: "a1b2c3", IDs: []string{id, "no.such-target"}, DryRun: true,
		UserHome: info.Home, Settings: elevate.Settings{LogAgeDays: 14, TmpAgeDays: 10, Whitelist: []string{"~/keep-me"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer files.Cleanup()

	h, err := elevate.OpenHelper(dir, "a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	res, err := execPlan(info, h)
	if err == nil {
		err = h.WriteResult(res)
	}
	h.Close()
	if err != nil {
		t.Fatal(err)
	}

	log, _ := oplog.Open(t.TempDir(), "clean", "a1b2c3")
	outs, err := elevate.Collect(files, nil, log)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range outs {
		got[o.ID] = o.Status
	}
	if got["no.such-target"] != "SKIPPED" {
		t.Errorf("unknown target: %v", got)
	}
	if s := got[id]; s != "DRYRUN" && s != "SKIPPED" {
		t.Errorf("%s: status %q (outcomes %+v)", id, s, outs)
	}
	if b, _ := os.ReadFile(log.Path()); len(b) == 0 && got[id] == "DRYRUN" {
		t.Error("helper log lines were not appended to the parent's log")
	}
}
