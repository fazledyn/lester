package elevate

import (
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestPlanRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f, err := WritePlan(dir, Plan{RunID: "abc123", IDs: []string{"linux.apt"}, UserHome: "/home/u"})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Cleanup()
	if runtime.GOOS != "windows" {
		for _, p := range []string{f.Plan, f.Result} {
			if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
				t.Errorf("%s mode %v", p, fi.Mode().Perm())
			}
		}
	}
	p, err := ReadPlan(f.Plan)
	if err != nil || p.RunID != "abc123" || len(p.IDs) != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := ReadResult(f.Result); err == nil {
		t.Fatal("empty result must be an error")
	}
	if err := WriteResult(f.Result, Result{RunID: "abc123", Outcomes: []Outcome{{ID: "linux.apt", Status: "REMOVED", Freed: 42}}}); err != nil {
		t.Fatal(err)
	}
	r, err := ReadResult(f.Result)
	if err != nil || r.Outcomes[0].Freed != 42 {
		t.Fatalf("%v %+v", err, r)
	}
	f.Cleanup()
	if _, err := os.Stat(f.Plan); !os.IsNotExist(err) {
		t.Fatal("cleanup left the plan behind")
	}
}

func TestReadPlanRejects(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, p Plan, mode os.FileMode) string {
		b, _ := json.Marshal(p)
		path := dir + "/" + name
		os.WriteFile(path, b, mode)
		os.Chmod(path, mode)
		return path
	}
	fresh := Plan{Format: FormatVersion, RunID: "x", Created: time.Now()}
	if _, err := ReadPlan(write("stale", Plan{Format: FormatVersion, Created: time.Now().Add(-time.Hour)}, 0o600)); err == nil {
		t.Error("stale plan accepted")
	}
	if _, err := ReadPlan(write("format", Plan{Format: 99, Created: time.Now()}, 0o600)); err == nil {
		t.Error("wrong format accepted")
	}
	if runtime.GOOS != "windows" {
		if _, err := ReadPlan(write("public", fresh, 0o644)); err == nil {
			t.Error("world-readable plan accepted")
		}
		os.Symlink(write("real", fresh, 0o600), dir+"/link")
		if _, err := ReadPlan(dir + "/link"); err == nil {
			t.Error("symlinked plan accepted")
		}
	}
	if _, err := ReadPlan(write("ok", fresh, 0o600)); err != nil {
		t.Errorf("valid plan rejected: %v", err)
	}
}
