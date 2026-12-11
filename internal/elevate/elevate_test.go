package elevate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func stateDir(t *testing.T) string {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(d, 0o700)
	return d
}

func TestPlanRoundTrip(t *testing.T) {
	dir := stateDir(t)
	f, err := WritePlan(dir, Plan{RunID: "abc123", IDs: []string{"linux.apt"}, UserHome: "/home/u",
		Settings: Settings{TmpAgeDays: 10, Whitelist: []string{"~/keep"}}})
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
	h, err := OpenHelper(dir, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	p, err := h.ReadPlan()
	if err != nil || p.RunID != "abc123" || len(p.IDs) != 1 || p.Settings.Whitelist[0] != "~/keep" {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := ReadResult(f.Result); err == nil {
		t.Fatal("empty result must be an error")
	}
	if err := h.WriteResult(Result{RunID: "abc123", Outcomes: []Outcome{{ID: "linux.apt", Status: "REMOVED", Freed: 42}}, Log: []string{"line"}}); err != nil {
		t.Fatal(err)
	}
	r, err := ReadResult(f.Result)
	if err != nil || r.Outcomes[0].Freed != 42 || r.Log[0] != "line" {
		t.Fatalf("%v %+v", err, r)
	}
	f.Cleanup()
	if _, err := os.Stat(f.Plan); !os.IsNotExist(err) {
		t.Fatal("cleanup left the plan behind")
	}
}

func TestHelperRejects(t *testing.T) {
	dir := stateDir(t)
	write := func(id string, p Plan, mode os.FileMode) {
		b, _ := json.Marshal(p)
		path := filepath.Join(dir, planName(id))
		os.WriteFile(path, b, mode)
		os.Chmod(path, mode)
	}
	read := func(id string) error {
		h, err := OpenHelper(dir, id)
		if err != nil {
			return err
		}
		defer h.Close()
		_, err = h.ReadPlan()
		return err
	}
	fresh := func(id string) Plan { return Plan{Format: FormatVersion, RunID: id, Created: time.Now()} }

	write("aaaaa1", Plan{Format: FormatVersion, RunID: "aaaaa1", Created: time.Now().Add(-time.Hour)}, 0o600)
	if read("aaaaa1") == nil {
		t.Error("stale plan accepted")
	}
	write("aaaaa2", Plan{Format: 99, RunID: "aaaaa2", Created: time.Now()}, 0o600)
	if read("aaaaa2") == nil {
		t.Error("wrong format accepted")
	}
	write("aaaaa3", fresh("bbbbbb"), 0o600)
	if read("aaaaa3") == nil {
		t.Error("plan for another run accepted")
	}
	if _, err := OpenHelper(dir, "../../etc"); err == nil {
		t.Error("path-like run id accepted")
	}
	if _, err := OpenHelper("relative/dir", "aaaaa4"); err == nil {
		t.Error("relative folder accepted")
	}
	if runtime.GOOS != "windows" {
		write("aaaaa5", fresh("aaaaa5"), 0o644)
		if read("aaaaa5") == nil {
			t.Error("world-readable plan accepted")
		}
		// A link to a file outside, or a hard link to it, is refused.
		outside := filepath.Join(stateDir(t), "target")
		b, _ := json.Marshal(fresh("aaaaa6"))
		os.WriteFile(outside, b, 0o600)
		os.Symlink(outside, filepath.Join(dir, planName("aaaaa6")))
		if read("aaaaa6") == nil {
			t.Error("symlinked plan accepted")
		}
		os.Link(outside, filepath.Join(dir, planName("aaaaa7")))
		if read("aaaaa7") == nil {
			t.Error("hard-linked plan accepted")
		}
		// The state folder itself must not be a link or shared.
		link := filepath.Join(stateDir(t), "statelink")
		os.Symlink(dir, link)
		if _, err := OpenHelper(link, "aaaaa8"); err == nil {
			t.Error("symlinked state folder accepted")
		}
		os.Chmod(dir, 0o777)
		if _, err := OpenHelper(dir, "aaaaa8"); err == nil {
			t.Error("world-writable state folder accepted")
		}
		os.Chmod(dir, 0o700)
	}
	write("aaaaa9", fresh("aaaaa9"), 0o600)
	if err := read("aaaaa9"); err != nil {
		t.Errorf("valid plan rejected: %v", err)
	}
}

// TestWriteResultRefusesLinks: the result must never be written through a
// link, the hole a root helper writing user-named paths would open.
func TestWriteResultRefusesLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks")
	}
	dir := stateDir(t)
	victim := filepath.Join(stateDir(t), "victim")
	os.WriteFile(victim, []byte("precious"), 0o600)
	for i, mk := range []func(string) error{
		func(p string) error { return os.Symlink(victim, p) },
		func(p string) error { return os.Link(victim, p) },
	} {
		id := []string{"cccccc", "dddddd"}[i]
		mk(filepath.Join(dir, resultName(id)))
		h, err := OpenHelper(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.WriteResult(Result{Error: "x"}); err == nil {
			t.Errorf("case %d: wrote through a link", i)
		}
		h.Close()
		if b, _ := os.ReadFile(victim); string(b) != "precious" {
			t.Fatalf("case %d: victim overwritten: %q", i, b)
		}
	}
}
