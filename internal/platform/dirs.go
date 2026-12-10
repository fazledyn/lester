package platform

import "path/filepath"

// Dirs are Lester's own config, state/log and cache directories.
type Dirs struct {
	Config string `json:"config"`
	State  string `json:"state"`
	Cache  string `json:"cache"`
}

// Dirs returns Lester's directories for this platform (PLAN.md §5).
func (i *Info) Dirs() Dirs {
	switch i.OS {
	case "darwin":
		return Dirs{
			Config: filepath.Join(i.Home, ".config", "lester"),
			State:  filepath.Join(i.Home, "Library", "Logs", "lester"),
			Cache:  filepath.Join(i.Home, "Library", "Caches", "lester"),
		}
	case "windows":
		appdata := i.env("APPDATA")
		if appdata == "" {
			appdata = filepath.Join(i.Home, "AppData", "Roaming")
		}
		local := i.env("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(i.Home, "AppData", "Local")
		}
		return Dirs{
			Config: filepath.Join(appdata, "lester"),
			State:  filepath.Join(local, "lester", "logs"),
			Cache:  filepath.Join(local, "lester", "cache"),
		}
	}
	return Dirs{
		Config: filepath.Join(i.env("XDG_CONFIG_HOME"), "lester"),
		State:  filepath.Join(i.env("XDG_STATE_HOME"), "lester"),
		Cache:  filepath.Join(i.env("XDG_CACHE_HOME"), "lester"),
	}
}
