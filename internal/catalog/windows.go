package catalog

import (
	"time"

	"github.com/fazledyn/lester/internal/sysops"
)

func windowsTargets() []*Target {
	win := []string{"windows"}
	return []*Target{
		{
			ID: "win.recycle-bin", Category: Trash, Name: "Recycle Bin", Risk: Safe, OS: win,
			Help: "Empties the Recycle Bin on all drives.",
			Size: func(Ctx, *Env) (int64, error) { return sysops.RecycleBinSize() },
			Run: func(_ Ctx, e *Env) (int64, error) {
				size, _ := sysops.RecycleBinSize()
				if e.DryRun || size == 0 {
					return size, nil
				}
				return size, sysops.EmptyRecycleBin()
			},
		},
		{
			ID: "win.temp", Category: UserCaches, Name: "Temporary files", Risk: Safe, OS: win,
			Help:      "Your %TEMP% folder, files older than a day. Files in use are skipped.",
			Paths:     Paths{"windows": {"%TEMP%/*"}},
			OlderThan: 24 * time.Hour,
		},
		{
			ID: "win.thumbcache", Category: UserCaches, Name: "Thumbnail and icon cache", Risk: Safe, OS: win,
			Help:  "Explorer thumbnail databases. Files Explorer has open are skipped.",
			Paths: Paths{"windows": {"%LOCALAPPDATA%/Microsoft/Windows/Explorer/{thumbcache,iconcache}_*.db"}},
		},
		{
			ID: "win.inetcache", Category: UserCaches, Name: "Internet cache (WinINet)", Risk: Safe, OS: win,
			Paths: Paths{"windows": {"%LOCALAPPDATA%/Microsoft/Windows/INetCache/*"}},
		},
		{
			ID: "win.crashdumps", Category: Logs, Name: "Crash dumps and error reports", Risk: Safe, OS: win,
			Paths: Paths{"windows": {"%LOCALAPPDATA%/CrashDumps/*", "%LOCALAPPDATA%/Microsoft/Windows/WER/{ReportArchive,ReportQueue}/*"}},
		},
		{
			ID: "win.scoop", Category: PkgMgrs, Name: "Scoop download cache", Risk: Safe, OS: win,
			Cmd:   [][]string{{"scoop", "cache", "rm", "*"}},
			Paths: Paths{"windows": {"~/scoop/cache/*"}},
		},
		{
			ID: "win.system-temp", Category: System, Name: "Windows temporary files", Risk: Safe, OS: win, Root: true,
			Help:      "C:\\Windows\\Temp, files older than a day.",
			Paths:     Paths{"windows": {"%WINDIR%/Temp/*"}},
			OlderThan: 24 * time.Hour,
		},
		{
			ID: "win.system-wer", Category: Logs, Name: "System error reports and minidumps", Risk: Safe, OS: win, Root: true,
			Paths: Paths{"windows": {"%ProgramData%/Microsoft/Windows/WER/{ReportArchive,ReportQueue,Temp}/*", "%WINDIR%/Minidump/*"}},
		},
		{
			ID: "win.memory-dump", Category: Logs, Name: "Full memory dump (MEMORY.DMP)", Risk: Moderate, OS: win, Root: true,
			Help:  "Written after a blue screen; only useful for debugging that crash.",
			Paths: Paths{"windows": {"%WINDIR%/MEMORY.DMP"}},
		},
		{
			ID: "win.cbs-logs", Category: Logs, Name: "Component servicing logs", Risk: Safe, OS: win, Root: true,
			Paths:     Paths{"windows": {"%WINDIR%/Logs/CBS/*.{log,cab}"}},
			OlderThan: 7 * 24 * time.Hour,
		},
		{
			ID: "win.delivery-optimization", Category: System, Name: "Delivery Optimization cache", Risk: Moderate, OS: win, Root: true,
			Help:  "Update pieces shared with other PCs.",
			Paths: Paths{"windows": {"%WINDIR%/ServiceProfiles/NetworkService/AppData/Local/Microsoft/Windows/DeliveryOptimization/Cache/*"}},
		},
		{
			ID: "win.update-cache", Category: System, Name: "Windows Update download cache", Risk: Advanced, OS: win, Root: true,
			Help:  "Stops Windows Update and BITS, clears SoftwareDistribution\\Download, then starts them again.",
			Paths: Paths{"windows": {"%WINDIR%/SoftwareDistribution/Download/*"}},
			Run:   windowsUpdateClean,
		},
		{
			ID: "win.component-store", Category: System, Name: "Component store cleanup (DISM)", Risk: Advanced, OS: win, Root: true,
			Help:     "DISM /StartComponentCleanup: removes superseded Windows components. Slow (minutes); size cannot be estimated.",
			Requires: []string{"dism"},
			Cmd:      [][]string{{"dism", "/Online", "/Cleanup-Image", "/StartComponentCleanup"}}, CmdOnly: true,
		},
		{
			ID: "win.wsl-disks", Category: WSL, Name: "WSL and Docker virtual disks (info)", Risk: Advanced, OS: win, Hint: true,
			Help: "Virtual disks don't shrink when files inside are deleted. To reclaim space: `wsl --shutdown`, then " +
				"`wsl --manage <distro> --set-sparse true`, or Optimize-VHD / diskpart `compact vdisk`.",
			Paths: Paths{"windows": {"%LOCALAPPDATA%/Packages/*/LocalState/ext4.vhdx", "%LOCALAPPDATA%/wsl/*/ext4.vhdx", "%LOCALAPPDATA%/Docker/wsl/**/*.vhdx"}},
		},
	}
}

func windowsUpdateClean(ctx Ctx, e *Env) (int64, error) {
	if e.DryRun {
		return e.Remove(ctx)
	}
	services := []string{"wuauserv", "bits"}
	var stopped []string
	defer func() {
		for _, s := range stopped {
			_ = sysops.StartService(s)
		}
	}()
	for _, s := range services {
		was, err := sysops.StopService(ctx, s)
		if err != nil {
			return 0, err
		}
		if was {
			stopped = append(stopped, s)
		}
	}
	return e.Remove(ctx)
}
