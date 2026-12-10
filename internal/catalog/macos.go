package catalog

import (
	"strings"
	"time"
)

func macTargets() []*Target {
	mac := []string{"darwin"}
	return []*Target{
		{
			ID: "mac.trash", Category: Trash, Name: "Trash", Risk: Safe, OS: mac,
			Help:  "Empties your Trash. macOS may require Full Disk Access for your terminal.",
			Paths: Paths{"darwin": {"~/.Trash/*"}},
		},
		{
			ID: "mac.user-caches", Category: UserCaches, Name: "Application caches", Risk: Safe, OS: mac, Generic: true,
			Help:    "Everything else in ~/Library/Caches. Apps rebuild their caches as needed.",
			Paths:   Paths{"darwin": {"~/Library/Caches/*"}},
			Exclude: []string{"~/Library/Caches/lester", "~/Library/Caches/com.apple.HomeKit", "~/Library/Caches/CloudKit", "~/Library/Caches/com.apple.Safari"},
		},
		{
			ID: "mac.user-logs", Category: Logs, Name: "User logs and crash reports", Risk: Safe, OS: mac,
			Help:    "~/Library/Logs, including DiagnosticReports.",
			Paths:   Paths{"darwin": {"~/Library/Logs/*"}},
			Exclude: []string{"~/Library/Logs/lester"},
			Generic: true,
		},
		{
			ID: "mac.xcode-derived", Category: DevTools, Name: "Xcode DerivedData", Risk: Safe, OS: mac,
			Help:      "Xcode build products and indexes. Projects rebuild on next build.",
			Paths:     Paths{"darwin": {"~/Library/Developer/Xcode/DerivedData/*"}},
			Processes: []string{"Xcode"},
		},
		{
			ID: "mac.xcode-archives", Category: DevTools, Name: "Xcode archives", Risk: Moderate, OS: mac,
			Help:  "Archived app builds (needed to symbolicate old crash reports).",
			Paths: Paths{"darwin": {"~/Library/Developer/Xcode/Archives/*"}},
		},
		{
			ID: "mac.xcode-device-support", Category: DevTools, Name: "Xcode device support files", Risk: Moderate, OS: mac,
			Help:  "Symbols copied from devices; Xcode copies them again when a device connects.",
			Paths: Paths{"darwin": {"~/Library/Developer/Xcode/*DeviceSupport/*"}},
		},
		{
			ID: "mac.simulator-caches", Category: DevTools, Name: "Simulator caches", Risk: Safe, OS: mac,
			Help:  "CoreSimulator caches.",
			Paths: Paths{"darwin": {"~/Library/Developer/CoreSimulator/Caches/*"}},
		},
		{
			ID: "mac.simulators-unavailable", Category: DevTools, Name: "Unavailable simulators", Risk: Advanced, OS: mac,
			Help:     "xcrun simctl delete unavailable: removes simulators whose runtime is gone.",
			Cmd:      [][]string{{"xcrun", "simctl", "delete", "unavailable"}},
			CmdOnly:  true,
			Requires: []string{"xcrun"},
		},
		{
			ID: "mac.homebrew", Category: PkgMgrs, Name: "Homebrew cache and old versions", Risk: Safe, OS: mac,
			Help:  "brew cleanup --prune=all -s: old formula versions and downloads.",
			Cmd:   [][]string{{"brew", "cleanup", "--prune=all", "-s"}},
			Paths: Paths{"darwin": {"~/Library/Caches/Homebrew/*"}},
		},
		{
			ID: "mac.cocoapods", Category: DevTools, Name: "CocoaPods cache", Risk: Safe, OS: mac,
			Paths: Paths{"darwin": {"~/Library/Caches/CocoaPods/*"}},
		},
		{
			ID: "mac.ipsw", Category: UserCaches, Name: "iOS/iPadOS firmware files", Risk: Safe, OS: mac,
			Help:  "Downloaded device firmware (.ipsw); re-downloaded if ever needed.",
			Paths: Paths{"darwin": {"~/Library/iTunes/*Software Updates/*.ipsw", "~/Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware/*.ipsw"}},
		},
		{
			ID: "mac.incomplete-downloads", Category: UserCaches, Name: "Incomplete downloads", Risk: Safe, OS: mac,
			Help:      "Abandoned partial downloads in ~/Downloads older than a day.",
			Paths:     Paths{"darwin": {"~/Downloads/*.{download,crdownload,part,partial}"}},
			OlderThan: 24 * time.Hour,
		},
		{
			ID: "mac.mail-downloads", Category: UserCaches, Name: "Mail attachment copies", Risk: Moderate, OS: mac,
			Help:      "Copies of attachments you opened from Mail, older than 30 days. The originals stay in your mailbox.",
			Paths:     Paths{"darwin": {"~/Library/Containers/com.apple.mail/Data/Library/Mail Downloads/*"}},
			OlderThan: 30 * 24 * time.Hour,
		},
		{
			ID: "mac.system-caches", Category: System, Name: "System-wide caches", Risk: Moderate, OS: mac, Root: true,
			Help:  "/Library/Caches.",
			Paths: Paths{"darwin": {"/Library/Caches/*"}},
		},
		{
			ID: "mac.system-logs", Category: Logs, Name: "System logs and rotated logs", Risk: Safe, OS: mac, Root: true,
			Help:  "/Library/Logs and compressed or rotated logs in /var/log.",
			Paths: Paths{"darwin": {"/Library/Logs/*", "/private/var/log/**/*.{gz,bz2}", "/private/var/log/**/*.[0-9]"}},
		},
		{
			ID: "mac.tm-snapshots", Category: System, Name: "Time Machine local snapshots", Risk: Advanced, OS: mac, Root: true,
			Help:     "Local APFS snapshots kept by Time Machine. Backups on your backup disk are untouched.",
			Requires: []string{"tmutil"},
			Run:      tmutilDeleteSnapshots,
		},
		{
			ID: "mac.ios-backups", Category: UserCaches, Name: "iPhone/iPad backups (info)", Risk: Advanced, OS: mac, Hint: true,
			Help:  "Local device backups. Shown for information only: manage them in Finder.",
			Paths: Paths{"darwin": {"~/Library/Application Support/MobileSync/Backup"}},
		},
	}
}

func tmutilDeleteSnapshots(ctx Ctx, e *Env) (int64, error) {
	out, err := e.Exec(ctx, "tmutil", "listlocalsnapshotdates", "/")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(out, "\n") {
		d := strings.TrimSpace(line)
		if len(d) < 10 || d[0] < '0' || d[0] > '9' {
			continue
		}
		if e.DryRun {
			continue
		}
		if _, err := e.Exec(ctx, "tmutil", "deletelocalsnapshots", d); err != nil {
			return 0, err
		}
	}
	return -1, nil // tmutil does not report sizes
}
