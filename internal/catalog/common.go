package catalog

// Cross-platform developer tools and containers (PLAN.md §7).
// Path keys: "*" = every OS, "darwin", "linux", "windows".

func commonTargets() []*Target {
	return []*Target{
		{
			ID: "dev.npm", Category: DevTools, Name: "npm cache", Risk: Safe,
			Help:  "Downloaded npm packages. npm re-downloads what it needs.",
			Cmd:   [][]string{{"npm", "cache", "clean", "--force"}},
			Paths: Paths{"darwin": {"~/.npm/_cacache"}, "linux": {"~/.npm/_cacache"}, "windows": {"%LOCALAPPDATA%/npm-cache/_cacache"}},
		},
		{
			ID: "dev.pnpm", UpTo: true, Category: DevTools, Name: "pnpm store (unreferenced)", Risk: Safe,
			Help:     "Removes packages no project references any more (pnpm store prune). Size shown is the whole store.",
			Cmd:      [][]string{{"pnpm", "store", "prune"}},
			CmdOnly:  true,
			Requires: []string{"pnpm"},
			Paths:    Paths{"darwin": {"~/Library/pnpm/store"}, "linux": {"$XDG_DATA_HOME/pnpm/store"}, "windows": {"%LOCALAPPDATA%/pnpm/store"}},
		},
		{
			ID: "dev.yarn", Category: DevTools, Name: "Yarn cache", Risk: Safe,
			Help:  "Yarn's package cache.",
			Cmd:   [][]string{{"yarn", "cache", "clean"}},
			Paths: Paths{"darwin": {"~/Library/Caches/Yarn/*"}, "linux": {"$XDG_CACHE_HOME/yarn/*"}, "windows": {"%LOCALAPPDATA%/Yarn/Cache/*"}},
		},
		{
			ID: "dev.bun", Category: DevTools, Name: "Bun cache", Risk: Safe,
			Help:  "Bun's install cache.",
			Paths: Paths{"*": {"~/.bun/install/cache/*"}},
		},
		{
			ID: "dev.pip", Category: DevTools, Name: "pip cache", Risk: Safe,
			Help:  "Downloaded and built Python wheels.",
			Paths: Paths{"darwin": {"~/Library/Caches/pip/*"}, "linux": {"$XDG_CACHE_HOME/pip/*"}, "windows": {"%LOCALAPPDATA%/pip/Cache/*"}},
		},
		{
			ID: "dev.uv", UpTo: true, Category: DevTools, Name: "uv cache (unused)", Risk: Safe,
			Help:     "Removes unused entries from uv's cache (uv cache prune). Size shown is the whole cache.",
			Cmd:      [][]string{{"uv", "cache", "prune"}},
			CmdOnly:  true,
			Requires: []string{"uv"},
			Paths:    Paths{"darwin": {"~/.cache/uv"}, "linux": {"$XDG_CACHE_HOME/uv"}, "windows": {"%LOCALAPPDATA%/uv/cache"}},
		},
		{
			ID: "dev.poetry", Category: DevTools, Name: "Poetry cache", Risk: Moderate,
			Help: "Poetry's package cache and artifacts.",
			Paths: Paths{
				"darwin":  {"~/Library/Caches/pypoetry/{cache,artifacts}/*"},
				"linux":   {"$XDG_CACHE_HOME/pypoetry/{cache,artifacts}/*"},
				"windows": {"%LOCALAPPDATA%/pypoetry/Cache/{cache,artifacts}/*"},
			},
		},
		{
			ID: "dev.conda", UpTo: true, Category: DevTools, Name: "Conda tarballs and index cache", Risk: Moderate,
			Help:     "conda clean --tarballs --index-cache --logfiles. Size shown is the whole pkgs directory.",
			Cmd:      [][]string{{"conda", "clean", "-y", "--tarballs", "--index-cache", "--logfiles"}},
			CmdOnly:  true,
			Requires: []string{"conda"},
			Paths:    Paths{"*": {"~/{anaconda3,miniconda3,miniforge3,mambaforge}/pkgs"}},
		},
		{
			ID: "dev.go-build", Category: DevTools, Name: "Go build cache", Risk: Safe,
			Help: "Compiled Go packages. Builds get slower once, then it refills.",
			Cmd:  [][]string{{"go", "clean", "-cache"}},
			Paths: Paths{
				"darwin":  {"$GOCACHE/*", "~/Library/Caches/go-build/*"},
				"linux":   {"$GOCACHE/*", "$XDG_CACHE_HOME/go-build/*"},
				"windows": {"%GOCACHE%/*", "%LOCALAPPDATA%/go-build/*"},
			},
		},
		{
			ID: "dev.go-mod", Category: DevTools, Name: "Go module cache", Risk: Moderate,
			Help:     "Downloaded Go modules (go clean -modcache). They are re-downloaded on the next build.",
			Cmd:      [][]string{{"go", "clean", "-modcache"}},
			CmdOnly:  true, // module files are read-only; only go can remove them cleanly
			Requires: []string{"go"},
			Paths:    Paths{"*": {"$GOMODCACHE", "~/go/pkg/mod"}},
		},
		{
			ID: "dev.cargo", Category: DevTools, Name: "Cargo and rustup downloads", Risk: Moderate,
			Help:  "Downloaded crates and rustup installers.",
			Paths: Paths{"*": {"~/.cargo/registry/cache/*", "~/.cargo/git/db/*", "~/.rustup/downloads/*"}},
		},
		{
			ID: "dev.gradle", Category: DevTools, Name: "Gradle caches", Risk: Moderate,
			Help:      "Gradle dependency caches, daemons and wrapper distributions.",
			Paths:     Paths{"*": {"~/.gradle/caches/*", "~/.gradle/daemon/*", "~/.gradle/wrapper/dists/*"}},
			Processes: []string{"java", "gradle"},
		},
		{
			ID: "dev.maven", Category: DevTools, Name: "Maven repository", Risk: Moderate,
			Help:  "Local Maven repository. Everything is re-downloaded on the next build.",
			Paths: Paths{"*": {"~/.m2/repository/*"}},
		},
		{
			ID: "dev.nuget", Category: DevTools, Name: "NuGet caches", Risk: Moderate,
			Help:  "NuGet package caches (dotnet nuget locals all --clear).",
			Cmd:   [][]string{{"dotnet", "nuget", "locals", "all", "--clear"}},
			Paths: Paths{"*": {"~/.nuget/packages/*"}, "darwin": {"~/.local/share/NuGet/v3-cache/*"}, "linux": {"$XDG_DATA_HOME/NuGet/v3-cache/*"}, "windows": {"%LOCALAPPDATA%/NuGet/v3-cache/*"}},
		},
		{
			ID: "dev.composer", Category: DevTools, Name: "Composer cache", Risk: Safe,
			Help:  "PHP Composer's download cache.",
			Paths: Paths{"*": {"~/.composer/cache/*"}, "darwin": {"~/Library/Caches/composer/*"}, "linux": {"$XDG_CACHE_HOME/composer/*"}, "windows": {"%LOCALAPPDATA%/Composer/*"}},
		},
		{
			ID: "dev.gem", Category: DevTools, Name: "RubyGems download cache", Risk: Safe,
			Help:  "Cached .gem files; installed gems are untouched.",
			Paths: Paths{"*": {"~/.gem/ruby/*/cache/*.gem"}},
		},
		{
			ID: "dev.pub", Category: DevTools, Name: "Dart/Flutter pub cache", Risk: Moderate,
			Help:  "Hosted Dart packages.",
			Paths: Paths{"darwin": {"~/.pub-cache/hosted/*"}, "linux": {"~/.pub-cache/hosted/*"}, "windows": {"%LOCALAPPDATA%/Pub/Cache/hosted/*"}},
		},
		{
			ID: "dev.node-gyp", Category: DevTools, Name: "node-gyp headers", Risk: Safe,
			Help:  "Node.js headers downloaded to build native addons.",
			Paths: Paths{"*": {"~/.node-gyp/*"}, "darwin": {"~/Library/Caches/node-gyp/*"}, "linux": {"$XDG_CACHE_HOME/node-gyp/*"}, "windows": {"%LOCALAPPDATA%/node-gyp/Cache/*"}},
		},
		{
			ID: "dev.electron", Category: DevTools, Name: "Electron downloads", Risk: Safe,
			Help:  "Electron binaries cached by electron-builder and friends.",
			Paths: Paths{"darwin": {"~/Library/Caches/electron/*", "~/Library/Caches/electron-builder/*"}, "linux": {"$XDG_CACHE_HOME/electron/*", "$XDG_CACHE_HOME/electron-builder/*"}, "windows": {"%LOCALAPPDATA%/electron/Cache/*", "%LOCALAPPDATA%/electron-builder/Cache/*"}},
		},
		{
			ID: "dev.playwright", Category: DevTools, Name: "Playwright browsers", Risk: Moderate,
			Help:  "Browsers downloaded by Playwright; reinstall with `npx playwright install`.",
			Paths: Paths{"darwin": {"~/Library/Caches/ms-playwright/*"}, "linux": {"$XDG_CACHE_HOME/ms-playwright/*"}, "windows": {"%LOCALAPPDATA%/ms-playwright/*"}},
		},
		{
			ID: "dev.android", Category: DevTools, Name: "Android build caches", Risk: Safe,
			Help:  "Android Gradle plugin build cache.",
			Paths: Paths{"*": {"~/.android/cache/*", "~/.android/build-cache/*"}},
		},
		{
			ID: "dev.jetbrains", Category: DevTools, Name: "JetBrains IDE caches and logs", Risk: Moderate,
			Help: "Index caches and logs. IDEs re-index on next start.",
			// Only rebuildable subfolders: the same folders also hold LocalHistory
			// (the IDE's record of past edits), which is user data.
			Paths: Paths{
				"darwin":  {"~/Library/Caches/JetBrains/*/" + jetbrainsCaches, "~/Library/Logs/JetBrains/*/*"},
				"linux":   {"$XDG_CACHE_HOME/JetBrains/*/" + jetbrainsCaches, "$XDG_CACHE_HOME/JetBrains/*/log/*"},
				"windows": {"%LOCALAPPDATA%/JetBrains/*/" + jetbrainsCaches, "%LOCALAPPDATA%/JetBrains/*/log/*"},
			},
			Processes: []string{"idea", "pycharm", "goland", "webstorm", "clion", "rider", "rubymine", "phpstorm", "datagrip", "studio"},
		},
		{
			ID: "dev.editors", Category: DevTools, Name: "VS Code / Cursor caches", Risk: Safe,
			Help: "Editor caches, downloaded extension packages and logs. Settings and extensions are untouched.",
			Paths: Paths{
				"darwin":  {"~/Library/Application Support/{Code,Code - Insiders,Cursor,VSCodium}/{Cache,CachedData,CachedExtensionVSIXs,Code Cache,GPUCache,logs}/*"},
				"linux":   {"$XDG_CONFIG_HOME/{Code,Code - Insiders,Cursor,VSCodium}/{Cache,CachedData,CachedExtensionVSIXs,Code Cache,GPUCache,logs}/*"},
				"windows": {"%APPDATA%/{Code,Code - Insiders,Cursor,VSCodium}/{Cache,CachedData,CachedExtensionVSIXs,Code Cache,GPUCache,logs}/*"},
			},
			Processes: []string{"Code", "code", "Cursor", "cursor", "Electron", "codium"},
		},
		{
			ID: "dev.huggingface", Category: DevTools, Name: "Hugging Face models (info)", Risk: Advanced, Hint: true,
			Help:  "Downloaded models and datasets. Shown for information only: remove them with huggingface-cli or the analyzer.",
			Paths: Paths{"*": {"~/.cache/huggingface"}},
		},
		{
			ID: "containers.docker", Category: Containers, Name: "Docker build cache and dangling images", Risk: Safe,
			Help:     "docker builder prune + docker image prune. Never touches volumes or running containers. Size is Docker's own estimate; unused build cache that is still referenced stays.",
			Requires: []string{"docker"},
			UpTo:     true,
			Size:     dockerDanglingSize,
			Run: func(ctx Ctx, e *Env) (int64, error) {
				return dockerPrune(ctx, e, dockerDanglingSize, []string{"builder", "prune", "-f"}, []string{"image", "prune", "-f"})
			},
		},
		{
			ID: "containers.docker-images", Category: Containers, Name: "Docker unused images (all)", Risk: Advanced,
			Help:     "docker image prune -a: removes every image not used by a container. They are pulled again when needed.",
			Requires: []string{"docker"},
			Size:     dockerImagesSize,
			Run: func(ctx Ctx, e *Env) (int64, error) {
				return dockerPrune(ctx, e, dockerImagesSize, []string{"image", "prune", "-a", "-f"})
			},
		},
		{
			ID: "containers.docker-build-cache", Category: Containers, Name: "Docker build cache (all)", Risk: Extreme,
			Help:     "docker builder prune -a: removes the whole build cache, not just dangling layers. The next builds start from scratch.",
			Requires: []string{"docker"},
			Size:     dockerBuildCacheSize,
			Run: func(ctx Ctx, e *Env) (int64, error) {
				return dockerPrune(ctx, e, dockerBuildCacheSize, []string{"builder", "prune", "-a", "-f"})
			},
		},
		{
			ID: "containers.docker-stopped", Category: Containers, Name: "Docker stopped containers and their logs", Risk: Extreme,
			Help:     "Removes the stopped containers listed (docker rm), with their logs and files written inside them. Running containers and all volumes are kept. Size is Docker's estimate and leaves out logs.",
			Requires: []string{"docker"},
			Size:     dockerStoppedSize,
			List:     dockerStoppedList,
			Run:      dockerRemoveStopped,
		},
		{
			ID: "containers.podman", Category: Containers, Name: "Podman dangling images and build cache", Risk: Safe,
			Help:     "podman image prune + podman builder prune. Never touches volumes.",
			Requires: []string{"podman"},
			Cmd:      [][]string{{"podman", "image", "prune", "-f"}, {"podman", "builder", "prune", "-f"}},
			CmdOnly:  true,
		},
	}
}

// jetbrainsCaches matches the rebuildable parts of a JetBrains system folder.
const jetbrainsCaches = "{caches,index,jcef_cache,tmp,compile-server}/*"
