package platform

import (
	"bufio"
	"os"
	"strings"
)

func detectOS(i *Info) {
	osr := parseOSRelease("/etc/os-release")
	if len(osr) == 0 {
		osr = parseOSRelease("/usr/lib/os-release")
	}
	i.Version = osr["PRETTY_NAME"]
	i.Distro = osr["ID"]
	i.DistroLike = distroFamily(osr["ID"], osr["ID_LIKE"])
	i.IsWSL, i.WSLDistro = detectWSL(i.Getenv)
	if fi, err := os.Stat("/run/systemd/system"); err == nil && fi.IsDir() {
		i.Systemd = true
	}
	i.IsElevated = isElevated()
	i.CanElevate = i.Has("sudo")
	for _, b := range []string{"apt-get", "dnf", "yum", "pacman", "zypper", "apk", "snap", "flatpak", "brew", "nix"} {
		if i.Has(b) {
			i.PkgMgrs = append(i.PkgMgrs, b)
		}
	}
}

func parseOSRelease(path string) map[string]string {
	m := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		m[k] = strings.Trim(v, `"'`)
	}
	return m
}

// distroFamily maps os-release ID / ID_LIKE to a coarse family.
func distroFamily(id, like string) string {
	words := strings.Fields(strings.ToLower(id + " " + like))
	has := func(xs ...string) bool {
		for _, w := range words {
			for _, x := range xs {
				if w == x {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("debian", "ubuntu", "linuxmint", "pop", "elementary", "kali", "raspbian"):
		return "debian"
	case has("fedora", "rhel", "centos", "rocky", "almalinux", "ol", "amzn"):
		return "fedora"
	case has("arch", "archlinux", "manjaro", "endeavouros", "cachyos"):
		return "arch"
	case has("suse", "opensuse", "opensuse-leap", "opensuse-tumbleweed", "sles"):
		return "suse"
	case has("alpine"):
		return "alpine"
	case id == "":
		return ""
	}
	return "other"
}

// detectWSL recognises WSL1/WSL2 from the kernel release string.
func detectWSL(getenv func(string) string) (bool, string) {
	distro := getenv("WSL_DISTRO_NAME")
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err == nil {
		r := strings.ToLower(string(b))
		if strings.Contains(r, "microsoft") || strings.Contains(r, "wsl") {
			return true, distro
		}
	}
	return distro != "", distro
}
