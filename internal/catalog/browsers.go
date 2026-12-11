package catalog

// Browser caches only: never profiles, cookies, history or passwords.

// Cache folders inside a Chromium profile and at the top of User Data.
const (
	chromiumProfileCaches = "/{Default,Profile *,Guest Profile}/{Cache,Code Cache,GPUCache,DawnCache,DawnGraphiteCache,DawnWebGPUCache,Service Worker/CacheStorage,Service Worker/ScriptCache}/*"
	chromiumTopCaches     = "/{ShaderCache,GrShaderCache,GraphiteDawnCache,component_crx_cache}/*"
)

func chromium(id, name string, mac, macCache, linux, linuxCache, win string, procs ...string) *Target {
	p := Paths{}
	add := func(goos, userData, cache string) {
		if userData != "" {
			p[goos] = append(p[goos], userData+chromiumProfileCaches, userData+chromiumTopCaches)
		}
		if cache != "" {
			p[goos] = append(p[goos], cache+"/*")
		}
	}
	add("darwin", mac, macCache)
	add("linux", linux, linuxCache)
	add("windows", win, "")
	return &Target{
		ID: id, Category: Browsers, Name: name + " cache", Risk: Safe,
		Help:      name + " web, code and GPU caches. Logins, history and settings are untouched.",
		Paths:     p,
		Processes: procs,
	}
}

func browserTargets() []*Target {
	return []*Target{
		chromium("browser.chrome", "Google Chrome",
			"~/Library/Application Support/Google/Chrome", "~/Library/Caches/Google/Chrome",
			"$XDG_CONFIG_HOME/google-chrome", "$XDG_CACHE_HOME/google-chrome",
			"%LOCALAPPDATA%/Google/Chrome/User Data", "Google Chrome", "chrome"),
		chromium("browser.chromium", "Chromium",
			"~/Library/Application Support/Chromium", "~/Library/Caches/Chromium",
			"$XDG_CONFIG_HOME/chromium", "$XDG_CACHE_HOME/chromium",
			"%LOCALAPPDATA%/Chromium/User Data", "Chromium", "chromium", "chromium-browser"),
		chromium("browser.edge", "Microsoft Edge",
			"~/Library/Application Support/Microsoft Edge", "~/Library/Caches/Microsoft Edge",
			"$XDG_CONFIG_HOME/microsoft-edge", "$XDG_CACHE_HOME/microsoft-edge",
			"%LOCALAPPDATA%/Microsoft/Edge/User Data", "Microsoft Edge", "msedge"),
		chromium("browser.brave", "Brave",
			"~/Library/Application Support/BraveSoftware/Brave-Browser", "~/Library/Caches/BraveSoftware/Brave-Browser",
			"$XDG_CONFIG_HOME/BraveSoftware/Brave-Browser", "$XDG_CACHE_HOME/BraveSoftware/Brave-Browser",
			"%LOCALAPPDATA%/BraveSoftware/Brave-Browser/User Data", "Brave Browser", "brave"),
		chromium("browser.vivaldi", "Vivaldi",
			"~/Library/Application Support/Vivaldi", "~/Library/Caches/Vivaldi",
			"$XDG_CONFIG_HOME/vivaldi", "$XDG_CACHE_HOME/vivaldi",
			"%LOCALAPPDATA%/Vivaldi/User Data", "Vivaldi", "vivaldi", "vivaldi-bin"),
		chromium("browser.arc", "Arc",
			"~/Library/Application Support/Arc/User Data", "~/Library/Caches/Arc",
			// Not on Windows: Arc is a Store app there, and its cache lives under
			// %LOCALAPPDATA%\Packages, which Lester protects as a whole.
			"", "", "", "Arc"),
		{
			ID: "browser.firefox", Category: Browsers, Name: "Firefox cache", Risk: Safe,
			Help: "Firefox's disk cache (cache2) for every profile. Logins, history and settings are untouched.",
			Paths: Paths{
				"darwin":  {"~/Library/Caches/Firefox/Profiles/*/cache2/*"},
				"linux":   {"$XDG_CACHE_HOME/mozilla/firefox/*/cache2/*", "~/snap/firefox/common/.cache/mozilla/firefox/*/cache2/*", "~/.var/app/org.mozilla.firefox/cache/mozilla/firefox/*/cache2/*"},
				"windows": {"%LOCALAPPDATA%/Mozilla/Firefox/Profiles/*/cache2/*"},
			},
			Processes: []string{"firefox", "Firefox"},
		},
		{
			ID: "browser.safari", Category: Browsers, Name: "Safari cache", Risk: Safe, OS: []string{"darwin"},
			Help:      "Safari's web cache. macOS may require Full Disk Access for your terminal to clean it.",
			Paths:     Paths{"darwin": {"~/Library/Caches/com.apple.Safari/*", "~/Library/Containers/com.apple.Safari/Data/Library/Caches/*"}},
			Processes: []string{"Safari"},
		},
	}
}
