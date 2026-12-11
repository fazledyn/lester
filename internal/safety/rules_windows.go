package safety

import (
	"path/filepath"

	"github.com/fazledyn/lester/internal/platform"
)

func rules(g *Guard, info *platform.Info) {
	env := func(k, def string) string {
		if v := info.Getenv(k); v != "" {
			return filepath.Clean(v)
		}
		return def
	}
	win := env("WINDIR", `C:\Windows`)
	sysDrive := filepath.VolumeName(win) + `\`
	pf := env("ProgramFiles", sysDrive+"Program Files")
	pf86 := env("ProgramFiles(x86)", sysDrive+"Program Files (x86)")
	pd := env("ProgramData", sysDrive+"ProgramData")
	users := filepath.Dir(info.Home)

	g.bareRoots = []string{win, pf, pf86, pd, users, filepath.Join(win, "Temp")}
	g.deny = []string{
		win, pf, pf86,
		filepath.Join(pd, "Microsoft", "Windows", "Start Menu"),
		filepath.Join(sysDrive, "System Volume Information"),
		filepath.Join(sysDrive, "$Recycle.Bin"), // emptied via the Shell API only
		filepath.Join(sysDrive, "Recovery"),
		filepath.Join(sysDrive, "pagefile.sys"), filepath.Join(sysDrive, "hiberfil.sys"), filepath.Join(sysDrive, "swapfile.sys"),
		filepath.Join(sysDrive, "Boot"), filepath.Join(sysDrive, "EFI"),
		filepath.Join(sysDrive, "bootmgr"), filepath.Join(sysDrive, "BOOTNXT"),
		filepath.Join(users, "Default"), filepath.Join(users, "All Users"),
	}
	g.allow = []string{
		filepath.Join(win, "Temp"),
		filepath.Join(win, "SoftwareDistribution", "Download"),
		filepath.Join(win, "Logs", "CBS"),
		filepath.Join(win, "Minidump"),
		filepath.Join(win, "MEMORY.DMP"),
		filepath.Join(win, "Panther"),
		filepath.Join(win, "ServiceProfiles", "NetworkService", "AppData", "Local", "Microsoft", "Windows", "DeliveryOptimization", "Cache"),
	}
	local := env("LOCALAPPDATA", filepath.Join(info.Home, "AppData", "Local"))
	roaming := env("APPDATA", filepath.Join(info.Home, "AppData", "Roaming"))
	g.protected = append(g.protected,
		filepath.Join(local, "Microsoft", "Credentials"), filepath.Join(roaming, "Microsoft", "Credentials"),
		filepath.Join(roaming, "Microsoft", "Protect"), filepath.Join(local, "Packages"),
		filepath.Join(info.Home, "OneDrive"),
	)
}
