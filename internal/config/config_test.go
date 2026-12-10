package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCreatesTemplate(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil || c.Clean.LogAgeDays != 14 {
		t.Fatalf("Load: %v %+v", err, c)
	}
	// The written template must itself parse to the defaults.
	c2, err := Load(dir)
	if err != nil || c2.Analyze.TopFiles != 50 || c2.PreselectModerate() {
		t.Fatalf("reload: %v %+v", err, c2)
	}
}

func TestLoadOverrides(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte("[clean]\npreselect=[\"safe\",\"moderate\"]\n"), 0o644)
	c, err := Load(dir)
	if err != nil || !c.PreselectModerate() || c.Clean.TmpAgeDays != 10 {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestLoadMalformed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte("[clean\n"), 0o644)
	if _, err := Load(dir); err == nil {
		t.Fatal("want error")
	}
}
