package safety

import "github.com/fazledyn/lester/internal/platform"

func rules(g *Guard, info *platform.Info) {
	g.bareRoots = []string{"/Applications", "/Library", "/System", "/Users", "/Volumes", "/opt", "/private", "/private/var", "/private/tmp", "/var", "/tmp", "/usr/local"}
	g.deny = []string{
		"/System", "/bin", "/sbin", "/usr", "/etc", "/private/etc", "/dev", "/cores",
		"/Library/Extensions", "/Library/Apple", "/Library/Keychains", "/Library/Security",
		"/var/db", "/private/var/db", "/private/var/vm", "/private/var/root", "/Applications",
		"/Library/LaunchDaemons", "/Library/LaunchAgents", "/Library/Preferences",
		"/Library/StartupItems", "/Library/PrivilegedHelperTools", "/opt/homebrew",
	}
	g.allow = []string{
		"/usr/local",
		"/private/var/db/diagnostics", "/private/var/db/DiagnosticPipeline", "/private/var/db/powerlog",
	}
	h := info.Home
	g.protected = append(g.protected,
		h+"/Library/Keychains", h+"/Library/Mail", h+"/Library/Messages",
		h+"/Library/Calendars", h+"/Library/Application Support/AddressBook",
		h+"/Library/Group Containers/group.com.apple.notes",
		h+"/Library/Mobile Documents", h+"/Library/CloudStorage", h+"/Library/Photos",
		h+"/Library/Application Support/1Password", h+"/Library/Group Containers/2BUA8C4S2C.com.1password",
	)
}
