package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func linuxTargets() []*Target {
	lin := []string{"linux"}
	return []*Target{
		{
			ID: "linux.trash", Category: Trash, Name: "Trash", Risk: Safe, OS: lin,
			Help:  "Empties your desktop Trash.",
			Paths: Paths{"linux": {"$XDG_DATA_HOME/Trash/files/*", "$XDG_DATA_HOME/Trash/info/*", "$XDG_DATA_HOME/Trash/expunged/*"}},
		},
		{
			ID: "linux.thumbnails", Category: UserCaches, Name: "Thumbnail cache", Risk: Safe, OS: lin,
			Paths: Paths{"linux": {"$XDG_CACHE_HOME/thumbnails/*"}},
		},
		{
			ID: "linux.user-caches", Category: UserCaches, Name: "Other application caches", Risk: Moderate, OS: lin, Generic: true,
			Help:    "Everything else in ~/.cache. Apps rebuild their caches as needed.",
			Paths:   Paths{"linux": {"$XDG_CACHE_HOME/*"}},
			Exclude: []string{"$XDG_CACHE_HOME/lester"},
		},
		{
			ID: "linux.flatpak-app-caches", Category: UserCaches, Name: "Flatpak app caches", Risk: Safe, OS: lin,
			Paths: Paths{"linux": {"~/.var/app/*/cache/*"}},
		},
		{
			ID: "linux.snap-app-caches", Category: UserCaches, Name: "Snap app caches", Risk: Safe, OS: lin,
			Paths: Paths{"linux": {"~/snap/*/common/.cache/*"}},
		},
		{
			ID: "linux.apt", Category: PkgMgrs, Name: "APT package cache", Risk: Safe, OS: lin, Root: true,
			Help: "apt-get clean: downloaded .deb files.", Requires: []string{"apt-get"},
			Cmd: [][]string{{"apt-get", "clean"}}, CmdOnly: true,
			Paths: Paths{"linux": {"/var/cache/apt/archives/*.deb", "/var/cache/apt/*.bin"}},
		},
		{
			ID: "linux.apt-autoremove", Category: PkgMgrs, Name: "Unused packages and old kernels", Risk: Advanced, OS: lin, Root: true,
			Help:     "apt-get autoremove --purge: packages nothing depends on, including old kernels. The running kernel is always kept by apt.",
			Requires: []string{"apt-get"},
			Cmd:      [][]string{{"apt-get", "autoremove", "--purge", "-y"}}, CmdOnly: true,
		},
		{
			ID: "linux.dnf", Category: PkgMgrs, Name: "DNF package cache", Risk: Safe, OS: lin, Root: true,
			Help: "dnf clean packages.", Requires: []string{"dnf"},
			Cmd: [][]string{{"dnf", "clean", "packages"}}, CmdOnly: true,
			Paths: Paths{"linux": {"/var/cache/dnf/**/*.rpm", "/var/cache/libdnf5/**/*.rpm"}},
		},
		{
			ID: "linux.pacman", UpTo: true, Category: PkgMgrs, Name: "Pacman package cache", Risk: Safe, OS: lin, Root: true,
			Help: "pacman -Sc: cached packages that are no longer installed.", Requires: []string{"pacman"},
			Cmd: [][]string{{"pacman", "-Sc", "--noconfirm"}}, CmdOnly: true,
			Paths: Paths{"linux": {"/var/cache/pacman/pkg/*"}},
		},
		{
			ID: "linux.zypper", Category: PkgMgrs, Name: "Zypper package cache", Risk: Safe, OS: lin, Root: true,
			Help: "zypper clean --all.", Requires: []string{"zypper"},
			Cmd: [][]string{{"zypper", "clean", "--all"}}, CmdOnly: true,
			Paths: Paths{"linux": {"/var/cache/zypp/packages/*"}},
		},
		{
			ID: "linux.apk", Category: PkgMgrs, Name: "Alpine apk cache", Risk: Safe, OS: lin, Root: true,
			Help: "apk cache clean.", Requires: []string{"apk"},
			Cmd: [][]string{{"apk", "cache", "clean"}}, CmdOnly: true,
			Paths: Paths{"linux": {"/var/cache/apk/*"}},
		},
		{
			ID: "linux.snap-revisions", Category: PkgMgrs, Name: "Old snap revisions", Risk: Safe, OS: lin, Root: true,
			Help:     "Disabled (superseded) snap revisions.",
			Requires: []string{"snap"},
			Size:     snapRevisionsSize,
			Run:      snapRevisionsRemove,
		},
		{
			ID: "linux.flatpak-unused", Category: PkgMgrs, Name: "Unused Flatpak runtimes", Risk: Safe, OS: lin,
			Help:     "flatpak uninstall --unused (your user installation).",
			Requires: []string{"flatpak"},
			Cmd:      [][]string{{"flatpak", "uninstall", "--user", "--unused", "-y", "--noninteractive"}}, CmdOnly: true,
		},
		{
			ID: "linux.flatpak-unused-system", Category: PkgMgrs, Name: "Unused Flatpak runtimes (system)", Risk: Safe, OS: lin, Root: true,
			Help:     "flatpak uninstall --system --unused.",
			Requires: []string{"flatpak"},
			Cmd:      [][]string{{"flatpak", "uninstall", "--system", "--unused", "-y", "--noninteractive"}}, CmdOnly: true,
		},
		{
			ID: "linux.journal", UpTo: true, Category: Logs, Name: "Systemd journal (older than 14 days)", Risk: Safe, OS: lin, Root: true,
			Help:     "journalctl --vacuum-time=14d. Size shown is the whole journal.",
			Requires: []string{"journalctl"},
			Systemd:  true, // without systemd (WSL by default, Alpine, Void) there is no journal
			Size:     journalSize,
			Cmd:      [][]string{{"journalctl", "--vacuum-time=14d"}}, CmdOnly: true,
		},
		{
			ID: "linux.rotated-logs", Category: Logs, Name: "Rotated logs", Risk: Safe, OS: lin, Root: true,
			Help:  "Compressed and numbered old logs in /var/log. Current logs are untouched.",
			Paths: Paths{"linux": {"/var/log/**/*.{gz,xz,bz2,zst,old}", "/var/log/**/*.[0-9]"}},
		},
		{
			ID: "linux.coredumps", Category: Logs, Name: "Core dumps and crash reports", Risk: Safe, OS: lin, Root: true,
			Paths: Paths{"linux": {"/var/lib/systemd/coredump/*", "/var/crash/*"}},
		},
		{
			ID: "linux.tmp", Category: System, Name: "Old temporary files", Risk: Advanced, OS: lin, Root: true,
			Help:  "Files in /tmp and /var/tmp untouched for 10 days. Sockets and pipes are always kept.",
			Paths: Paths{"linux": {"/tmp/*", "/var/tmp/*"}},
			// X11/ICE socket folders are made at boot and must survive;
			// systemd-private-* belong to running services (PrivateTmp).
			Exclude:   []string{"/tmp/.*-unix", "/tmp/systemd-private-*", "/var/tmp/systemd-private-*"},
			OlderThan: 10 * 24 * time.Hour,
		},
	}
}

// snapDisabled lists (name, revision) pairs from `snap list --all`.
func snapDisabled(ctx Ctx, e *Env) ([][2]string, error) {
	out, err := e.Exec(ctx, "snap", "list", "--all")
	if err != nil {
		return nil, err
	}
	return parseSnapDisabled(out), nil
}

func parseSnapDisabled(out string) [][2]string {
	var res [][2]string
	for i, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 6 {
			continue
		}
		if strings.Contains(f[len(f)-1], "disabled") {
			res = append(res, [2]string{f[0], f[2]})
		}
	}
	return res
}

func snapRevisionsSize(ctx Ctx, e *Env) (int64, error) {
	revs, err := snapDisabled(ctx, e)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, r := range revs {
		if fi, err := os.Stat(filepath.Join("/var/lib/snapd/snaps", fmt.Sprintf("%s_%s.snap", r[0], r[1]))); err == nil {
			total += fi.Size()
		}
	}
	return total, nil
}

func snapRevisionsRemove(ctx Ctx, e *Env) (int64, error) {
	size, _ := snapRevisionsSize(ctx, e)
	if e.DryRun {
		return size, nil
	}
	revs, err := snapDisabled(ctx, e)
	if err != nil {
		return 0, err
	}
	for _, r := range revs {
		if _, err := e.Exec(ctx, "snap", "remove", r[0], "--revision="+r[1]); err != nil {
			return 0, err
		}
	}
	return size, nil
}

func journalSize(ctx Ctx, e *Env) (int64, error) {
	out, err := e.Exec(ctx, "journalctl", "--disk-usage")
	if err != nil {
		return 0, err
	}
	// "Archived and active journals take up 1.2G in the file system."
	f := strings.Fields(out)
	for i, w := range f {
		if w == "up" && i+1 < len(f) {
			return ParseSize(f[i+1], 1024)
		}
	}
	return 0, fmt.Errorf("unexpected journalctl output: %q", out)
}
