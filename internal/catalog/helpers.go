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

// dockerBuildCacheSize is what `docker builder prune -a` frees: all build
// cache not in use by a running build.
func dockerBuildCacheSize(ctx Ctx, e *Env) (int64, error) {
	df, err := dockerDF(ctx, e)
	if err != nil {
		return 0, err
	}
	return df["Build Cache"], nil
}

// dockerStoppedSize is Docker's estimate for removing stopped containers:
// their writable layers (logs are not included).
func dockerStoppedSize(ctx Ctx, e *Env) (int64, error) {
	df, err := dockerDF(ctx, e)
	if err != nil {
		return 0, err
	}
	n := df["Containers"]
	if n == 0 {
		// Stopped containers that wrote nothing still take a little space
		// (their logs); report them as unknown rather than hiding them.
		if items, err := dockerStoppedList(ctx, e); err == nil && len(items) > 0 {
			return -1, nil
		}
	}
	return n, nil
}

// dockerStoppedList lists containers that are not running: exited, created
// (never started) and dead.
func dockerStoppedList(ctx Ctx, e *Env) ([]Item, error) {
	out, err := e.Exec(ctx, "docker", "ps", "-a", "--no-trunc",
		"--filter", "status=exited", "--filter", "status=created", "--filter", "status=dead",
		"--format", "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}")
	if err != nil {
		return nil, errors.New("Docker is not running")
	}
	var items []Item
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 4 || !isContainerID(f[0]) {
			continue
		}
		items = append(items, Item{ID: f[0], Label: fmt.Sprintf("%s  (%s)  %s", f[1], f[2], f[3])})
	}
	return items, nil
}

// isContainerID accepts Docker's hex IDs only, so nothing read from the
// docker output can turn into a command-line option.
func isContainerID(s string) bool {
	if len(s) < 12 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// dockerRemoveStopped removes exactly the containers the user confirmed.
// docker rm without -f refuses a container that has been started since,
// so a running container is never removed.
func dockerRemoveStopped(ctx Ctx, e *Env) (int64, error) {
	if e.DryRun {
		return dockerStoppedSize(ctx, e)
	}
	var ids []string
	for _, it := range e.Items {
		if isContainerID(it.ID) {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	before, _ := dockerDF(ctx, e)
	_, rmErr := e.Exec(ctx, append([]string{"docker", "rm", "--"}, ids...)...)
	after, err := dockerDF(ctx, e)
	var freed int64
	if err == nil && before != nil && before["Containers"] > after["Containers"] {
		freed = before["Containers"] - after["Containers"]
	}
	if rmErr != nil {
		return freed, fmt.Errorf("some containers were not removed (started again, or already gone): %v", rmErr)
	}
	return freed, nil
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
