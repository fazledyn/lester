package safety

import "github.com/fazledyn/lester/internal/platform"

func rules(g *Guard, info *platform.Info) {
	g.bareRoots = []string{"/home", "/var", "/tmp", "/var/tmp", "/var/log", "/var/cache", "/media", "/mnt", "/usr/local"}
	g.deny = []string{
		"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/usr", "/etc", "/boot", "/proc",
		"/sys", "/dev", "/run", "/root", "/srv", "/opt", "/snap", "/lost+found",
		"/var/lib", "/var/spool", "/var/mail",
		"/nix", "/efi", "/swapfile", "/swap.img", "/swap",
	}
	g.allow = []string{
		"/var/lib/systemd/coredump",
	}
	if info.IsWSL {
		// The Windows drives and WSL's own plumbing are never touched from inside WSL.
		g.deny = append(g.deny, "/mnt", "/usr/lib/wsl", "/init")
		g.denyWhy = map[string]string{
			"/mnt": "is on a Windows drive; clean it with lester.exe from Windows",
		}
	}
	h := info.Home
	g.protected = append(g.protected,
		h+"/.local/share/keyrings", h+"/.mozilla/firefox/profiles.ini", h+"/.pki",
	)
}
