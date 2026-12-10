package catalog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ParseSize parses sizes like "1.2GB", "512MB", "0B", "3.4kB" (base 1000,
// as Docker prints them) or "1.2G", "56.0M" (base 1024, as journalctl does).
func ParseSize(s string, base float64) (int64, error) {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) && (s[i] == '.' || (s[i] >= '0' && s[i] <= '9')) {
		i++
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, fmt.Errorf("bad size %q", s)
	}
	unit := strings.ToUpper(strings.TrimSpace(s[i:]))
	unit = strings.TrimSuffix(strings.TrimSuffix(unit, "IB"), "B")
	exp := strings.Index("KMGTPE", unit) + 1
	if unit != "" && exp == 0 {
		return 0, fmt.Errorf("bad unit in %q", s)
	}
	for ; exp > 0; exp-- {
		n *= base
	}
	return int64(n), nil
}

// dockerSize sums Docker's reclaimable estimate for images and build cache.
func dockerSize(ctx Ctx, e *Env) (int64, error) {
	out, err := e.Exec(ctx, "docker", "system", "df", "--format", "{{.Type}}\t{{.Reclaimable}}")
	if err != nil {
		return 0, errors.New("Docker is not running")
	}
	var total int64
	for _, line := range strings.Split(out, "\n") {
		typ, rec, ok := strings.Cut(line, "\t")
		if !ok || (typ != "Images" && typ != "Build Cache") {
			continue
		}
		rec, _, _ = strings.Cut(rec, " ") // "1.2GB (40%)"
		if n, err := ParseSize(rec, 1000); err == nil {
			total += n
		}
	}
	return total, nil
}

// dockerPrune runs prune commands and sums their "Total reclaimed space".
func dockerPrune(ctx Ctx, e *Env, cmds ...[]string) (int64, error) {
	if e.DryRun {
		return dockerSize(ctx, e)
	}
	var freed int64
	for _, c := range cmds {
		out, err := e.Exec(ctx, append([]string{"docker"}, c...)...)
		if err != nil {
			return freed, err
		}
		freed += parseReclaimed(out)
	}
	return freed, nil
}

func parseReclaimed(out string) int64 {
	var total int64
	for _, line := range strings.Split(out, "\n") {
		if _, v, ok := strings.Cut(line, "Total reclaimed space:"); ok {
			if n, err := ParseSize(v, 1000); err == nil {
				total += n
			}
		}
	}
	return total
}
