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

// dockerDF returns Docker's reclaimable estimates by type ("Images",
// "Build Cache", ...).
func dockerDF(ctx Ctx, e *Env) (map[string]int64, error) {
	out, err := e.Exec(ctx, "docker", "system", "df", "--format", "{{.Type}}\t{{.Reclaimable}}")
	if err != nil {
		return nil, errors.New("Docker is not running")
	}
	m := map[string]int64{}
	for _, line := range strings.Split(out, "\n") {
		typ, rec, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		rec, _, _ = strings.Cut(rec, " ") // "1.2GB (40%)"
		if n, err := ParseSize(rec, 1000); err == nil {
			m[typ] = n
		}
	}
	return m, nil
}

// dockerDanglingSize estimates what `docker builder prune` + `docker image
// prune` free: the build cache plus untagged (dangling) images.
func dockerDanglingSize(ctx Ctx, e *Env) (int64, error) {
	df, err := dockerDF(ctx, e)
	if err != nil {
		return 0, err
	}
	total := df["Build Cache"]
	out, err := e.Exec(ctx, "docker", "images", "--filter", "dangling=true", "--format", "{{.Size}}")
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			if n, err := ParseSize(strings.TrimSpace(line), 1000); err == nil {
				total += n
			}
		}
	}
	return total, nil
}

// dockerImagesSize estimates what `docker image prune -a` frees: every
// image no container uses (Docker's "reclaimable" for images).
func dockerImagesSize(ctx Ctx, e *Env) (int64, error) {
	df, err := dockerDF(ctx, e)
	if err != nil {
		return 0, err
	}
	return df["Images"], nil
}

// dockerPrune runs prune commands and sums the space they report. In a
// dry run it returns the estimate instead.
func dockerPrune(ctx Ctx, e *Env, estimate func(Ctx, *Env) (int64, error), cmds ...[]string) (int64, error) {
	if e.DryRun {
		return estimate(ctx, e)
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
		// Classic docker prints "Total reclaimed space: 1.2GB"; builder
		// prune through buildx prints "Total:\t1.2GB".
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "Total reclaimed space:")
		if !ok {
			v, ok = strings.CutPrefix(strings.TrimSpace(line), "Total:")
		}
		if ok {
			if n, err := ParseSize(strings.TrimSpace(v), 1000); err == nil {
				total += n
			}
		}
	}
	return total
}
