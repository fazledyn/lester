package cleaner

import (
	"context"
	"encoding/csv"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// runningProcesses returns lower-cased names of running programs, without
// directories or ".exe". On failure it returns an empty set (and targets
// are then preselected as usual).
func runningProcesses(ctx context.Context) map[string]bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	set := map[string]bool{}
	if runtime.GOOS == "windows" {
		out, err := exec.CommandContext(ctx, "tasklist", "/fo", "csv", "/nh").Output()
		if err != nil {
			return set
		}
		recs, _ := csv.NewReader(strings.NewReader(string(out))).ReadAll()
		for _, r := range recs {
			if len(r) > 0 {
				set[procKey(r[0])] = true
			}
		}
		return set
	}
	out, err := exec.CommandContext(ctx, "ps", "-axo", "comm=").Output()
	if err != nil {
		return set
	}
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			set[procKey(line)] = true
		}
	}
	return set
}

func procKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return strings.TrimSuffix(name, ".exe")
}

// whichRunning returns the names in want that are running. Linux truncates
// process names to 15 characters, so prefixes of that length also match.
func whichRunning(running map[string]bool, want []string) []string {
	var hit []string
	for _, w := range want {
		k := procKey(w)
		if running[k] || (len(k) > 15 && running[k[:15]]) {
			hit = append(hit, w)
		}
	}
	return hit
}

// base is filepath.Base that tolerates either separator.
func base(p string) string { return filepath.Base(filepath.FromSlash(p)) }
