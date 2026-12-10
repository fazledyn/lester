# Lester — Implementation Plan

> `lester` is a single cross-platform Go binary for finding and reclaiming disk space. It has a keyboard-driven terminal UI.
> It targets **macOS (Apple Silicon, arm64)**, **Windows 10/11**, **WSL2** and **Linux**.

## 1. Context and goals

[tw93/mole](https://github.com/tw93/mole) is a strong disk cleaner, but it is mostly Bash, macOS-first, and needs a separate branch or fork for each OS. [mole-for-ubuntu-and-friends](https://github.com/ccyisafool/mole-for-ubuntu-and-friends) is a Bash port for apt/dnf/pacman. Neither runs natively on Windows, and neither knows about WSL.

Lester provides the same kind of tool as **one statically linked Go binary**, with OS-specific behaviour selected by build tags and runtime detection.

**v1 scope** (as decided):
1. **`clean`**: find and remove caches, logs, trash, and developer and package-manager caches.
2. **`analyze`**: an interactive disk-usage explorer, similar to ncdu, that can delete what you mark.
3. An interactive **main menu**: run `lester` with no arguments to get it.

**Out of v1, on the roadmap (§14):** `purge` (project build artifacts), `uninstall` (apps plus leftovers), `status` (live system monitor), `optimize`, and self-update.

**Decisions already made:**

| Topic | Decision |
|---|---|
| Delete mode | **Permanent delete**, always after a preview and a confirmation. `--dry-run` is available everywhere. |
| Privileges | Lester runs as a normal user by default. Items that need admin rights are shown with a 🔒 badge. If you select one, Lester re-runs **only those items** elevated: `sudo` on Unix, a UAC prompt on Windows. |
| Distribution | GitHub Releases built with GoReleaser: darwin/linux/windows × amd64/arm64. |
| Language | Go. Pure Go with `CGO_ENABLED=0`, so cross-compiling is trivial. |
| Name | Project "Lester", binary `lester` (`lester.exe` on Windows). |

**Non-goals for v1:** GUI, background daemon, scheduled cleaning, cloud sync.

**Licensing:** mole is GPL-3.0. Lester is a clean-room implementation: we study features and list *facts* such as well-known cache paths, but copy **no code**. Lester is licensed under MIT.

---

## 2. Feature reference (from studying the two repos)

### Ideas to adopt
- A main menu driven by arrows or `j/k` and Enter, with number shortcuts and `q`/Esc to quit.
- Every cleanup goes through **one deletion function** guarded by a path validator, a deny-list and a whitelist. mole's `validate_path_for_deletion` and the Ubuntu port's `safe_rm` both work this way.
- **Clean by category**, with a size per category, a preview, and a confirmation.
- Use a tool's **own cleanup command** where one exists, instead of deleting its files with `rm`: `docker builder prune`, `apt-get clean`, `journalctl --vacuum-time`, `brew cleanup`, `snap remove --revision`, `flatpak uninstall --unused`.
- Docker: never touch volumes, never delete `/var/lib/docker` directly, and parse the "Total reclaimed space" line.
- A whitelist file with one glob per line. If it can't be read, **fail closed**: abort rather than ignore it.
- An operation log with lines like `REMOVED|SKIPPED|FAILED path (detail)` and a run ID, rotated at 5 MB.
- Timeouts on every probe, where a timeout or unknown result means **keep**.
- Analyzer: a Bubble Tea UI with a bar per entry, drill-in and back, a "largest files" view, multi-select, and delete after confirmation.
- In the analyzer, show "heavy" directories (`node_modules`, `.git`, `target`, `.venv`, …) **folded**, without descending into them, so large trees don't look noisy.
- Refuse to run as root or Administrator by default; elevate only for specific items.
- On Linux, detect the distro from `/etc/os-release` `ID`/`ID_LIKE` and check that the package-manager binary actually exists.

### Gaps Lester fills
- Native Windows support, plus awareness of WSL (neither repo has either).
- Linux items the Ubuntu port skips: zypper, coredumps, `/var/crash`, old `/tmp` files, and system-wide flatpak installs.
- A single binary with no runtime dependencies on `du`, `find`, `awk` or `fzf`.
- Machine-readable `--json` output for both `clean` and `analyze`.

---

## 3. Tech stack

| Concern | Choice |
|---|---|
| Go version | Go 1.25 (installed locally: 1.25.2) |
| Module | `github.com/fazledyn/lester` |
| CLI framework | `github.com/spf13/cobra`: subcommands, flags, shell completions |
| TUI | `github.com/charmbracelet/bubbletea` (Elm-style), `bubbles` (list, spinner, progress, viewport, textinput, key/help), `lipgloss` (styling). Use Bubble Tea v2 if it is stable when work starts, otherwise v1.3.x, and pin the version. |
| Disk and partition info | `github.com/shirou/gopsutil/v4/disk` (free/used per mount) |
| OS syscalls | `golang.org/x/sys/unix`, `golang.org/x/sys/windows` |
| Glob matching | `github.com/bmatcuk/doublestar/v4`, for whitelist and target patterns with `**` |
| Config | TOML via `github.com/BurntSushi/toml` |
| Concurrency | `golang.org/x/sync/errgroup`, plus a semaphore for bounded parallel sizing |
| Byte formatting | Own `internal/units` package (IEC/SI, `1.2 GiB`) |
| TUI tests | `github.com/charmbracelet/x/exp/teatest` (golden-file tests) |
| Release | GoReleaser and GitHub Actions |

---

## 4. Repository layout

```
lester/
├── cmd/lester/main.go              # entry point: sets version via -ldflags, calls cli.Execute()
├── internal/
│   ├── cli/                        # cobra commands
│   │   ├── root.go                 # no args → TUI main menu; global flags
│   │   ├── clean.go  analyze.go  whitelist.go  targets.go
│   │   ├── doctor.go  history.go  version.go  completion.go
│   │   └── internal_exec.go        # hidden `lester __exec-plan` used by elevation
│   ├── platform/                   # what OS, where things live
│   │   ├── platform.go             # type Info {OS, Arch, IsWSL, Distro, PkgMgrs, IsElevated, Home…}
│   │   ├── detect_darwin.go  detect_linux.go  detect_windows.go
│   │   ├── wsl.go                  # WSL detection (linux build only)
│   │   ├── dirs.go                 # config/state/log/cache dirs per OS
│   │   └── opener_*.go             # open / xdg-open / wslview / explorer
│   ├── safety/                     # the only gate in front of deletion
│   │   ├── validate.go             # Validate(path, allowedRoot) error
│   │   ├── deny_darwin.go  deny_linux.go  deny_windows.go
│   │   ├── protected.go            # protected home dirs (~/.ssh, Documents, …)
│   │   └── whitelist.go            # load, match, fail closed
│   ├── fsutil/
│   │   ├── size.go                 # concurrent DirSize(ctx) → (apparent, onDisk, files)
│   │   ├── size_unix.go            # st_blocks*512, inode dedupe, st_dev mount boundary
│   │   ├── size_windows.go         # file size, skip reparse points/junctions
│   │   ├── remove.go               # SafeRemove: never follows links; per-file errors collected
│   │   └── remove_windows.go       # clear read-only attribute, handle sharing violations
│   ├── catalog/                    # declarative cleanup targets
│   │   ├── target.go               # Target, Category, Risk, Action types
│   │   ├── common.go               # cross-platform dev caches (npm, pip, go, cargo, …)
│   │   ├── darwin.go  linux.go  windows.go  wsl.go
│   │   └── registry.go             # For(platform.Info) []Target
│   ├── cleaner/
│   │   ├── scan.go                 # resolve globs → candidates, size them in parallel
│   │   ├── plan.go                 # Plan{Items, TotalBytes, NeedsElevation}; JSON-serialisable
│   │   ├── execute.go              # run a plan: SafeRemove or native command; stream progress events
│   │   └── command.go              # native command runner with timeout and output parsing
│   ├── elevate/
│   │   ├── elevate_unix.go         # sudo re-exec of `lester __exec-plan <file>`
│   │   └── elevate_windows.go      # ShellExecuteEx "runas" + wait + read result file
│   ├── analyzer/
│   │   ├── walker.go               # parallel walker; streams progress
│   │   ├── tree.go                 # Node{Name, Size, Children, IsDir, Folded, ModTime}
│   │   └── topfiles.go             # min-heap of the N largest files
│   ├── oplog/                      # append-only operation log + rotation
│   ├── config/                     # config.toml load/save, defaults
│   ├── units/                      # byte formatting
│   └── tui/
│       ├── app.go                  # root model; routes between screens
│       ├── theme/                  # lipgloss styles, adaptive light/dark, NO_COLOR
│       ├── keys/                   # shared key.Binding map + help
│       ├── components/             # checklist tree, size bar, confirm dialog, toast
│       ├── menu/                   # main menu screen
│       ├── clean/                  # scan → select → confirm → run → summary
│       └── analyze/                # explorer, top-files view, delete flow
├── testdata/                       # fake home trees used by tests
├── .goreleaser.yaml
├── .github/workflows/{ci.yml,release.yml}
├── Makefile                        # build, test, lint, snapshot
├── README.md  LICENSE  PLAN.md
```

Platform code is split **only** by filename build tags (`_darwin.go`, `_linux.go`, `_windows.go`; `_unix.go` uses `//go:build unix`). WSL is a **runtime** variant of the linux build, not a separate build target.

---

## 5. Platform layer (`internal/platform`)

`platform.Detect()` returns `Info`, which is computed once and passed down. Nothing else reads `runtime.GOOS`.

| Field | darwin | linux | windows |
|---|---|---|---|
| OS, Arch | `runtime` | `runtime` | `runtime` |
| Version | `sw_vers -productVersion` | `/etc/os-release` `PRETTY_NAME` | `RtlGetVersion` (x/sys/windows) |
| `IsWSL` | – | `/proc/sys/kernel/osrelease` contains `microsoft`/`WSL`, or `WSL_DISTRO_NAME` is set | – |
| Distro family | – | `ID`/`ID_LIKE` → debian / fedora-rhel / arch / suse / alpine / other | – |
| Package managers | `brew` on PATH | apt, dnf, yum, pacman, zypper, apk, snap, flatpak (each checked with `exec.LookPath`) | winget, scoop, choco (informational) |
| `IsElevated` | `os.Geteuid()==0` | `os.Geteuid()==0` | `windows.GetCurrentProcessToken().IsElevated()` |
| Home | `os.UserHomeDir` | `os.UserHomeDir`; if running under sudo, use `SUDO_USER`'s home | `%USERPROFILE%` |
| Env paths | – | `XDG_CACHE_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME` honoured | `%LOCALAPPDATA%`, `%APPDATA%`, `%TEMP%`, `%WINDIR%`, `%ProgramData%` via `windows.KnownFolderPath` |

**Lester's own directories:**

| | Config | State/logs | Cache |
|---|---|---|---|
| macOS | `~/.config/lester/` | `~/Library/Logs/lester/` | `~/Library/Caches/lester/` |
| Linux/WSL | `$XDG_CONFIG_HOME/lester/` | `$XDG_STATE_HOME/lester/` | `$XDG_CACHE_HOME/lester/` |
| Windows | `%APPDATA%\lester\` | `%LOCALAPPDATA%\lester\logs\` | `%LOCALAPPDATA%\lester\cache\` |

**Running as root:** if Lester is launched as root or Administrator without the hidden `__exec-plan` command, it shows a warning and requires `--allow-root`. This mirrors mole and prevents accidentally cleaning root's home instead of yours.

---

## 6. Safety engine (`internal/safety`), the most important component

Every file-system deletion goes through `fsutil.SafeRemove(target, path)`, which calls `safety.Validate` first. A CI lint enforces this: a `go vet`-style grep fails the build if `os.Remove` or `os.RemoveAll` appears outside `internal/fsutil/remove*.go`.

`Validate(path string, allowedRoot string) error` rejects the path if any of these hold:
1. It is empty, not absolute, contains NUL or control characters, or has a `..` component after `filepath.Clean`.
2. It **is** a bare root: `/`, `C:\`, a volume root, the home directory itself, `/Users`, `/home`, `C:\Users`, `C:\Windows`, `/Applications`, `/Library`, `/System`, or a mount point.
3. It falls under the OS deny-list:
   - **darwin:** `/System`, `/bin`, `/sbin`, `/usr` (except `/usr/local`), `/etc`, `/private/etc`, `/Library/Extensions`, `/var/db` (except diagnostics), `/Applications` itself.
   - **linux:** `/bin /sbin /lib* /usr /etc /boot /proc /sys /dev /run /root /srv /opt /snap /lost+found` (except explicit allow entries such as `/var/cache/apt/archives`).
   - **WSL:** everything under `/mnt/*` (the Windows drives) and `/usr/lib/wsl`.
   - **windows:** `%WINDIR%` (except `%WINDIR%\Temp`, `SoftwareDistribution\Download`, `Logs\CBS` when explicitly targeted), `Program Files*`, `%ProgramData%\Microsoft\Windows\Start Menu`, `System Volume Information`, `$Recycle.Bin` (emptied only through the Shell API).
4. After `filepath.EvalSymlinks` on **every ancestor**, it does not lie inside the target's declared `allowedRoot`. Symlink resolution can only cause a rejection, never permission.
5. It is a protected user path or lies under one: `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.kube/config`, keychains, password-manager data, and the standard folders themselves (`Documents`, `Desktop`, `Pictures`, `Music`, `Videos`, `Downloads`). Their *contents* may be targeted only by the analyzer when you mark them explicitly.
6. It matches a whitelist glob.

**Deletion itself (`SafeRemove`):**
- Uses `Lstat`, and never follows symlinks, junctions or reparse points. A link is removed as a link.
- Does not cross file-system boundaries: compare `st_dev` on Unix and the volume serial on Windows. This matters on WSL (`/mnt/c`) and macOS (`/Volumes`).
- Walks bottom-up and collects per-file errors instead of aborting. "Permission denied" and Windows sharing violations (file in use) become `SKIPPED`, not fatal.
- On Windows, clears the `FILE_ATTRIBUTE_READONLY` attribute before removing.
- With `--dry-run`, everything up to the actual unlink runs, including validation, sizing and logging (logged as `DRYRUN`).
- Every removal writes one oplog line: `2026-12-10T03:08:00Z run=7f3a clean REMOVED /path (1.2 GiB)`.

**Whitelist:** `<config>/whitelist`. One doublestar glob per line, with `~` and `%VARS%` expanded and `#` for comments. A whitelist that exists but can't be parsed causes **abort**. You can manage it with `lester whitelist add|remove|list|edit` and with `w` in the clean TUI, which toggles the highlighted item.

**Process awareness:** before cleaning browser or IDE caches, check whether the owning process is running (gopsutil `process`). If it is, the item is marked "⚠ running", left unselected by default, and shown with a warning.

**Fuzz tests:** `FuzzValidate` checks that no generated path escapes `allowedRoot` or touches a deny-list prefix.

---

## 7. Cleanup catalog (`internal/catalog`)

Targets are **declarative Go data**, not scattered logic:

```go
type Target struct {
    ID          string        // "dev.npm", "linux.apt", "win.wu-cache"
    Category    Category      // System, UserCaches, Logs, Trash, Browsers, DevTools, PackageMgrs, Containers, WSL
    Name, Help  string
    Risk        Risk          // Safe (preselected) | Moderate (re-download cost) | Advanced (system / slow)
    Root        bool          // needs elevation 🔒
    Paths       []string      // glob patterns with ~, $XDG_*, %LOCALAPPDATA% expansion
    AllowedRoot string        // deletion must stay inside this
    MinAge      time.Duration // only files older than this (logs, /tmp)
    Contents    bool          // delete children, keep the directory itself (default true)
    Command     *NativeCmd    // optional: use the tool's own cleaner instead of Paths
    Sizer       *NativeCmd    // optional: size via tool (docker system df, journalctl --disk-usage)
    Requires    []string      // binaries that must exist (docker, brew, apt-get…)
    Processes   []string      // owning processes for "running" warning
}
```

`common.go` defines a target once, with path variants per OS. `registry.For(info)` filters by OS, WSL status, present binaries and existing paths.

**v1 target list.** Section headers are categories. 🔒 means it needs elevation; *(M)* means Moderate and *(A)* means Advanced, both not preselected.

### Cross-platform developer tools (`common.go`)
Native commands are used where they exist, with direct paths as the fallback.

| Tool | Native command | Path (mac / linux / windows) |
|---|---|---|
| npm | `npm cache clean --force` | `~/.npm/_cacache` / same / `%LOCALAPPDATA%\npm-cache` |
| pnpm | `pnpm store prune` | `~/Library/pnpm/store` / `~/.local/share/pnpm/store` / `%LOCALAPPDATA%\pnpm\store` |
| yarn | `yarn cache clean` | `~/Library/Caches/Yarn` / `~/.cache/yarn` / `%LOCALAPPDATA%\Yarn\Cache` |
| bun | `bun pm cache rm` | `~/.bun/install/cache` |
| pip | `pip cache purge` | `~/Library/Caches/pip` / `~/.cache/pip` / `%LOCALAPPDATA%\pip\Cache` |
| uv | `uv cache prune` | `~/.cache/uv` / same / `%LOCALAPPDATA%\uv\cache` |
| poetry *(M)* | – | `~/Library/Caches/pypoetry` / `~/.cache/pypoetry` / `%LOCALAPPDATA%\pypoetry\Cache` |
| conda *(M)* | `conda clean -y --tarballs --index-cache --logfiles` | – |
| Go build cache | `go clean -cache` | `go env GOCACHE` |
| Go module cache *(M)* | `go clean -modcache` | `go env GOMODCACHE` |
| Cargo *(M)* | – | `~/.cargo/registry/cache`, `~/.cargo/git/db`, `~/.rustup/downloads` |
| Gradle *(M)* | – | `~/.gradle/caches`, `~/.gradle/daemon`, `~/.gradle/wrapper/dists` |
| Maven *(M)* | – | `~/.m2/repository` |
| NuGet *(M)* | `dotnet nuget locals all --clear` | `~/.nuget/packages`, `%LOCALAPPDATA%\NuGet\v3-cache` |
| Composer, Gem, Pub, Hex, opam | – | well-known cache directories |
| Front-end build caches | – | `~/.cache/{node-gyp,electron,ms-playwright*,prisma,turbo}`; Windows `%LOCALAPPDATA%\ms-playwright` |
| JetBrains caches/logs *(M)* | – | `~/Library/Caches/JetBrains` / `~/.cache/JetBrains` / `%LOCALAPPDATA%\JetBrains\*\caches` |
| VS Code / Cursor caches | – | `Cache`, `CachedData`, `CachedExtensionVSIXs`, `logs` under each editor's app-data directory |
| HuggingFace *(A, info only)* | – | `~/.cache/huggingface`: shown, never preselected |
| Docker | `docker builder prune -f`, `docker image prune -f`; `-a` only as *(A)*; never volumes | sized via `docker system df` |
| Podman | `podman image prune -f`, `podman builder prune -f` | – |

### Browsers (all OSes; caches only, never profiles, cookies or history)
- Chrome, Chromium, Edge, Brave, Vivaldi, Opera, Arc: the `Cache`, `Code Cache`, `GPUCache`, `Service Worker/CacheStorage` and `ShaderCache` folders under each profile. Profiles are found with a glob (`*/Default`, `*/Profile *`).
- Firefox: `cache2` per profile (`~/Library/Caches/Firefox/Profiles/*/cache2`, `~/.cache/mozilla/firefox/*/cache2`, `%LOCALAPPDATA%\Mozilla\Firefox\Profiles\*\cache2`).
- Safari *(mac)*: `~/Library/Caches/com.apple.Safari`.
- Snap and Flatpak browsers *(linux)*: `~/snap/{firefox,chromium}/common/.cache`, `~/.var/app/*/cache`.

### macOS (`darwin.go`)
- **User caches:** `~/Library/Caches/*`. Children are enumerated individually, and Lester's own cache and anything whitelisted are excluded.
- **Logs:** `~/Library/Logs/*`, `~/Library/Logs/DiagnosticReports`.
- **Trash:** `~/.Trash/*`.
- **Xcode:** `~/Library/Developer/Xcode/DerivedData`; *(M)* `Archives`, `*DeviceSupport`; *(A)* unavailable simulators via `xcrun simctl delete unavailable`; `~/Library/Developer/CoreSimulator/Caches`.
- **Homebrew:** `brew cleanup --prune=all -s`, `~/Library/Caches/Homebrew`.
- **CocoaPods** `~/Library/Caches/CocoaPods`, **Android** `~/.android/cache`, `~/.android/build-cache`.
- **iOS firmware and updates:** `~/Library/iTunes/*Software Updates/*.ipsw`.
- **Incomplete downloads:** `~/Downloads/*.{download,crdownload,part}` older than 1 day.
- **Mail downloads:** files in `~/Library/Containers/com.apple.mail/Data/Library/Mail Downloads` older than 30 days.
- **System 🔒:**
  - `/Library/Caches/*`, `/Library/Logs/*`, `/private/var/log/*` (rotated `*.gz`, `*.bz2`, `*.[0-9]` only).
  - `/Library/Logs/DiagnosticReports/*`.
  - *(A)* `tmutil listlocalsnapshots /` → `tmutil deletelocalsnapshots <date>`.
- **Hints** (shown, not cleaned): iOS backups (`~/Library/Application Support/MobileSync/Backup`), large `~/Movies` and `~/Downloads`.

### Linux (`linux.go`)
- **User caches:** `~/.cache/*` children *(M)*; the safe default subset is `thumbnails`, `fontconfig`, browser caches and dev caches above.
- **Trash:** `~/.local/share/Trash/{files,info}` and `/media/*/.Trash-$UID` (same-device check applies).
- **Package caches 🔒:**
  - apt: `apt-get clean`, *(M)* `apt-get autoremove --purge -y`.
  - dnf/yum: `dnf clean packages`.
  - pacman: `paccache -rk2` if present, else `pacman -Sc --noconfirm`.
  - zypper: `zypper clean --all`.
  - apk: `apk cache clean`.
  - Size measured from the cache directory.
- **Journald 🔒:** `journalctl --vacuum-time=14d` (age configurable), sized with `journalctl --disk-usage`. Skipped when there is no systemd (common on WSL).
- **Rotated logs 🔒:** `/var/log/**/*.{gz,old,1..9}`.
- **Coredumps 🔒:** `/var/lib/systemd/coredump/*`, `/var/crash/*`.
- **Temp 🔒 (A):** files in `/tmp` and `/var/tmp` older than 10 days, owned by the user or (elevated) any owner, skipping sockets and lock files.
- **Snap 🔒:** disabled revisions (`snap list --all` → `snap remove <name> --revision=<rev>`), *(M)* `snap saved` → `snap forget`.
- **Flatpak:** `flatpak uninstall --unused -y` (user), and 🔒 `--system` as well; `~/.var/app/*/cache`.
- **Old kernels 🔒 (A):** Debian/Ubuntu only, via `apt-get autoremove --purge`. The running kernel (`uname -r`) is always kept. On other distros this shows as a hint only.

### WSL (`wsl.go`, added on top of the Linux targets when `IsWSL`)
- Every Linux target applies. `/mnt/*` is denied and walks never cross into drvfs (`st_dev` and fstype `9p`/`drvfs`).
- **Virtual-disk reclaim hint.** Freeing space inside WSL does **not** shrink the Windows `ext4.vhdx`. After a clean, Lester:
  - runs `fstrim -av` 🔒 when available, *(A)*
  - prints step-by-step guidance: `wsl --shutdown`, then `wsl --manage <distro> --set-sparse true` (newer WSL) or `Optimize-VHD` / `diskpart compact vdisk`
  - includes the detected `WSL_DISTRO_NAME`

### Windows (`windows.go`)
- **User temp:** `%TEMP%\*` (files older than 1 day; locked files skipped).
- **System temp 🔒:** `%WINDIR%\Temp\*`.
- **Recycle Bin:** sized with `SHQueryRecycleBinW` and emptied with `SHEmptyRecycleBinW(SHERB_NOCONFIRMATION|NOPROGRESSUI|NOSOUND)`, both through `x/sys/windows` `NewLazySystemDLL("shell32.dll")`. Never deleted as files.
- **Thumbnail and icon cache:** `%LOCALAPPDATA%\Microsoft\Windows\Explorer\thumbcache_*.db`, `iconcache_*.db` (locked files skipped).
- **INetCache:** `%LOCALAPPDATA%\Microsoft\Windows\INetCache\*`.
- **Crash dumps and WER:** `%LOCALAPPDATA%\CrashDumps`, `%LOCALAPPDATA%\Microsoft\Windows\WER\{ReportArchive,ReportQueue}`; 🔒 `%ProgramData%\Microsoft\Windows\WER\*`, `%WINDIR%\Minidump`, `%WINDIR%\MEMORY.DMP` *(M)*.
- **Windows Update download cache 🔒 (A):** stop `wuauserv` and `bits` through the Service Control Manager (`x/sys/windows/svc/mgr`), clear `%WINDIR%\SoftwareDistribution\Download\*`, then restart both services. The restart always runs, using `defer`.
- **Delivery Optimization 🔒 (M):** `%WINDIR%\ServiceProfiles\NetworkService\AppData\Local\Microsoft\Windows\DeliveryOptimization\Cache`.
- **Component store 🔒 (A):** `DISM /Online /Cleanup-Image /StartComponentCleanup`. Slow; shown with a warning, and never sized up front (estimate shown as "unknown").
- **Logs 🔒:** `%WINDIR%\Logs\CBS\*.log` older than 7 days, `%WINDIR%\Panther` *(M)*.
- **Package managers:** Scoop `scoop cache rm *`, and `%LOCALAPPDATA%\Microsoft\WinGet\...\Cache` (no Chocolatey in v1).
- **Docker Desktop and WSL disks (info only):** report the sizes of `docker_data.vhdx` and each distro's `ext4.vhdx` as read-only Windows files, with compaction hints. Lester never cleans inside a distro from the Windows side.

---

## 8. Clean engine (`internal/cleaner`)

1. **Scan.** `registry.For(info)` gives the targets.
   - For each target, glob expansion produces candidate paths.
   - A pool sizes them in parallel: `errgroup` with `SetLimit(runtime.NumCPU()*2)`, a 20 s timeout per target, and `ctx` cancellation from the TUI.
   - Progress is streamed as `tea.Msg` events: `ScanStarted{id}`, `ScanProgress{id, bytes}`, `ScanDone{id, Result}`.
   - Sizes are computed with `fsutil.DirSize`: on-disk size via `st_blocks` on Unix and logical size on Windows, inodes deduplicated, no crossing of mount points.
2. **Plan.** You pick targets, either in the TUI or with `--only`, `--category` or `--all-safe`. That produces a `Plan{RunID, Items[], NeedsElevation bool}`, which is serialisable to JSON.
3. **Execute.**
   - Items that don't need elevation run in-process: native commands first, then file removals, each item under its own timeout.
   - Elevated items are split into a sub-plan file, `0600` in Lester's state directory, and handed to `elevate.Run(subplan)` (§9).
   - The engine merges results and computes bytes freed. It uses the drop in free disk space (gopsutil) as a cross-check, especially for native commands. For Docker it parses "Total reclaimed space".
4. **Report.** You get a per-item status (`REMOVED`/`SKIPPED`/`FAILED`/`DRYRUN`) with bytes and an error summary, the oplog path, and on WSL the vhdx hint.

**Non-interactive CLI:**
```
lester clean                      # TUI (if TTY) else prints plan and exits non-zero without --yes
lester clean --dry-run            # scan + show what would be removed
lester clean --all-safe --yes     # clean every Safe target without prompting
lester clean --only dev.npm,win.temp --yes
lester clean --category browsers,devtools --dry-run --json
lester clean --no-elevate         # skip 🔒 items silently
lester targets [--json]           # list catalog for this machine with IDs, risk, root, sizes (--size)
```

---

## 9. Elevation (`internal/elevate`)

The design rule is that **the elevated process runs the same binary and the same safety engine, on a plan it re-validates**.

- **Unix (macOS, Linux, WSL).** Run `sudo -- <abs path of os.Executable()> __exec-plan --plan <file> --result <file> --user-home <home>`.
  - `sudo` prompts in the terminal. The TUI suspends (`tea.ExecProcess`) so the password prompt is visible, then resumes.
  - The child refuses plan files not owned by `SUDO_UID` or with mode other than `0600`.
  - It re-runs `safety.Validate` on every path and writes results as JSON.
  - If `sudo` is missing (minimal containers), 🔒 items show as unavailable.
- **Windows.** Run `ShellExecuteExW` with the verb `runas` on `lester.exe __exec-plan …`, then `WaitForSingleObject` and read the result file.
  - The UAC prompt appears; if you decline, the 🔒 items are marked `SKIPPED (elevation denied)`.
  - The elevated child has no console of its own, so progress is reported through the result file. The TUI shows a spinner, "Waiting for elevated helper…".
- `__exec-plan` is hidden from help, accepts only plan files (no arbitrary paths or commands), and native commands come **only** from catalog IDs, never from strings in the plan. This stops a tampered plan file from running anything arbitrary.

---

## 10. Disk analyzer (`internal/analyzer` + `tui/analyze`)

**Scanning**
- A parallel walker: a bounded pool of goroutines that `os.ReadDir` each directory and use `Lstat` for sizes. It streams `{files, bytes, currentPath}` progress about 10 times a second so the UI stays live.
- It builds a `Node` tree with each directory's size aggregated from its children.
  - On Unix, hardlinks are de-duplicated by `(dev, ino)`, and the walk never crosses mount points (unless `--cross-mounts`).
  - Symlinks, junctions and reparse points are counted as their own size and never followed.
- A **folded** directory list (`node_modules`, `.git`, `target`, `.venv`, `venv`, `__pycache__`, `DerivedData`, `Pods`, `.gradle`, `.cache`) is sized but its children are shown only on demand. This keeps big trees readable.
- A min-heap of the top 50 largest files feeds the "Large files" view.
- Defaults:
  - The path defaults to the home directory.
  - `lester analyze /` on Unix, or `C:\` on Windows, works, but asks first when Lester is not elevated: some directories will be unreadable and are shown as `⚠ n unreadable`.
  - The overview screen (no path given) lists home, the main volumes or drives with used/free space from gopsutil, and Downloads, with a jump into each.
- Optional cache (stretch goal): a gob-encoded tree in `<cache>/analyze/`, keyed by path, reused when directory mtimes are unchanged. Deferred unless scans prove slow.

**Analyzer TUI**
```
 Lester › Analyze  ~/                                   Used 412.3 GiB / 494.4 GiB  (82 GiB free)
 ──────────────────────────────────────────────────────────────────────────────────────────────
 ▸ 128.4 GiB  ██████████████████████░░░░░░  31.2%  Library/
    54.1 GiB  ████████░░░░░░░░░░░░░░░░░░░░  13.1%  github/
    40.0 GiB  ██████░░░░░░░░░░░░░░░░░░░░░░   9.7%  Downloads/
 [x] 12.7 GiB  ██░░░░░░░░░░░░░░░░░░░░░░░░░░   3.1%  node_modules/  (folded)
 ...
 ──────────────────────────────────────────────────────────────────────────────────────────────
 ↑/↓ move  enter/→ open  ←/⌫ back  space mark  d delete  t large files  s sort  / filter  o open  r rescan  ? help  q quit
```

| Key | Action |
|---|---|
| `↑/↓`, `k/j` | Move |
| `g/G`, PgUp/PgDn | Jump to top or bottom, page up or down |
| `enter`, `→`, `l` | Enter directory (or unfold) |
| `←`, `h`, `backspace` | Go up |
| `space` | Mark or unmark (several allowed) |
| `d` / `delete` | Delete marked items (or the current one). A confirm dialog lists the paths and total; you must press `y` to confirm. |
| `t` | Toggle the Large files view |
| `s` | Cycle sort: size, name, modified time |
| `/` | Filter by name |
| `o` | Open in Finder, Explorer or the file manager (`open`, `explorer.exe /select,`, `xdg-open`, `wslview`) |
| `r` | Rescan the current directory |
| `?` | Full help |
| `q`, `esc`, `ctrl+c` | Quit (`esc` first clears the filter or closes the dialog) |

Deleting from the analyzer goes through `SafeRemove`, with `allowedRoot` set to the scan root. Protected paths (§6.5) cannot be deleted even if marked; they show a 🛡 badge. `--dry-run` applies here too.

**CLI:** `lester analyze [path] [--json] [--top N] [--depth N] [--cross-mounts]`. `--json` prints the tree truncated to `--depth`, without a TUI, for scripting.

---

## 11. TUI design (`internal/tui`)

**Architecture**
- One root `tea.Model` (`app.go`) holds the screen stack: `menu → clean | analyze`. Each screen is its own model with `Init/Update/View`, and Esc pops the stack.
- Long work (scanning, sizing, executing) runs in goroutines that send messages through a `chan tea.Msg` bridged by a `tea.Cmd` listener. `ctx` cancellation runs on quit.
- `theme` uses lipgloss adaptive colours, honours `NO_COLOR` and `--no-color`, and falls back to ASCII for bars and checkboxes when `TERM=dumb` or on legacy Windows conhost. Windows Terminal handles UTF-8 and truecolor; Lester enables VT mode with `windows.SetConsoleMode` (`ENABLE_VIRTUAL_TERMINAL_PROCESSING`).
- Layout responds to `tea.WindowSizeMsg`. The minimum is 60×15; below that Lester shows "terminal too small".
- `keys` holds one shared `key.Map` with `bubbles/help`, giving a short help line in the footer and the full list on `?`.

**Main menu (run `lester` with no arguments)**
```
  ╭─ Lester ─────────────────────────────────╮
  │  macOS 15.x · arm64 · 82 GiB free of 494 │
  ╰──────────────────────────────────────────╯
  ▸ 1  Clean       Free up caches, logs, trash
    2  Analyze     Explore what's using disk space
    ─────────────────────────────────────────
    3  Whitelist   Manage protected paths
    4  History     Recent cleanup runs
    5  Doctor      Platform & permission info
  ↑/↓ move · enter select · 1-5 jump · q quit
```
Keys: arrows or `j/k`, Enter, `1–9` to jump, `q`/Esc to quit. When roadmap features ship they appear here as extra items.

**Clean flow (screens)**
1. **Scanning.** Each category has a spinner and a running total; per-target results appear as they finish. You can move on as soon as the scan is done; `esc` cancels.
2. **Select.** A collapsible checklist tree:
   ```
   ▾ [✓] Developer tools                     18.4 GiB
       [✓] npm cache                          3.1 GiB
       [ ] Gradle caches            (M)       9.2 GiB
       [✓] Go build cache                     6.1 GiB
   ▸ [~] Browsers  ⚠ Chrome running           2.2 GiB
   ▸ [ ] System logs                🔒        1.4 GiB
   ─────────────────────────────────────────────────
   Selected: 9.2 GiB in 7 items (1 needs admin)
   ```
   Keys: `space` toggles, `→`/`←` expand or collapse, `a` selects all Safe, `n` selects none, `i` opens a details pane (paths, command, risk, help text), `w` whitelists the item, `enter` continues to Review.
3. **Review.** A summary showing the number of items, the total, the 🔒 count, and "permanent: cannot be undone". `y` or Enter confirms, `b` goes back. Dry-run mode shows a banner and confirms without deleting anything.
4. **Running.** A progress bar by bytes and the current item. Before 🔒 items the TUI suspends for sudo, or waits on UAC.
5. **Summary.** Freed space (with the before/after free-space delta), skipped and failed items with reasons, the log path and the WSL hint. Enter returns to the menu.

---

## 12. Config and other commands

`<config>/config.toml` (created on first run with comments):
```toml
[clean]
log_age_days = 14          # journald/rotated-logs threshold
tmp_age_days = 10
preselect = ["safe"]       # or ["safe","moderate"]
disabled_targets = []      # catalog IDs never shown
[analyze]
fold = ["node_modules",".git","target",".venv","DerivedData","Pods",".gradle"]
top_files = 50
[ui]
color = "auto"             # auto|always|never
ascii = false
```

- `lester whitelist add|remove|list|edit` (edit opens `$EDITOR`, or `notepad` on Windows).
- `lester history [--limit N] [--json]` summarises the oplog by run ID: date, freed bytes, item count.
- `lester doctor` reports the detected platform, WSL, distro, package managers, elevation available (sudo present?), config and log paths, terminal capabilities, and whitelist validity. Ask users for this output in bug reports.
- `lester version` prints the version, commit, build date and go version (set through ldflags).
- `lester completion bash|zsh|fish|powershell` comes from cobra.
- Global flags: `--dry-run`, `--yes`, `--json`, `--no-color`, `--debug` (verbose log to stderr and file), `--allow-root`.
- Exit codes: `0` ok, `1` error, `2` usage error, `3` some items failed, `4` aborted by the user.

---

## 13. Milestones

Each milestone ends with green CI on all three OS runners.

**M0: Scaffold (½ day)**
- `go mod init github.com/fazledyn/lester`, cobra root, `version`, a Makefile, and `golangci-lint` config.
- CI matrix: `macos-latest` (arm64), `ubuntu-latest`, `windows-latest`, with build, vet, test and lint on each. Cross-compile check: `GOOS={darwin,linux,windows} GOARCH={amd64,arm64} go build ./...`.

**M1: Platform, units, oplog, config**
- `platform.Detect` per OS plus WSL detection, `lester doctor`.
- Directory helpers, config load/save, oplog with rotation.

**M2: Safety and filesystem**
- `safety.Validate`, deny-lists, protected paths, whitelist (fail closed).
- `fsutil.DirSize` (Unix/Windows) and `SafeRemove` (Unix/Windows), with table tests on a temp fake home: symlink escape, junction escape (Windows), `..`, mount boundary, read-only files, locked files.
- `FuzzValidate`, and the CI grep that bans stray `os.RemoveAll`.

**M3: Catalog and clean engine, CLI only**
- The `Target` model, `common.go`, and the darwin, linux and windows catalogs.
- Scan, plan and execute with native commands and timeouts; `lester targets`; `lester clean --dry-run/--only/--all-safe/--json/--yes`.
- Tests run the scanner against `testdata/` trees through an injectable `Env` (home and env vars), so tests never touch your real home directory.

**M4: TUI foundation and clean screens**
- Theme, keys, components (checklist tree, confirm dialog, size bar), and the main menu.
- Clean flow: scan, select, review, run, summary. `teatest` golden tests for each screen at a fixed 100×30 size.

**M5: Elevation**
- `__exec-plan`, sudo re-exec with TUI suspend, Windows `runas` with the result file, ownership and mode checks on the plan file, and catalog-ID-only commands.
- Windows Update service stop and restart, Recycle Bin through the Shell API, journald, the apt family, snap and flatpak.

**M6: Analyzer**
- Walker (parallel, hardlink dedupe, mount boundary, folding), top-files heap, overview screen, explorer TUI, delete flow, `--json`.
- Benchmark: scanning `~` on the M4 Air should be at or near `du -sh ~` speed. Tune worker count.

**M7: WSL polish and Windows console polish**
- WSL: drvfs exclusion, vhdx size and the compaction hint, `wslview`.
- Windows: VT mode, ASCII fallback, path-length handling with `\\?\` prefix for long paths.

**M8: Release**
- `.goreleaser.yaml`:
  - builds: `CGO_ENABLED=0`, darwin/linux/windows × amd64/arm64, `-trimpath -ldflags "-s -w -X …version"`
  - archives: tar.gz, and zip for Windows
  - `checksums.txt`
  - changelog
- `release.yml` runs on a `v*` tag.
- Optional: SLSA or GitHub artifact attestation, an `install.sh` that verifies checksums, and a macOS note about the quarantine attribute (`xattr -d com.apple.quarantine`) because the binary is unsigned. Notarization is a later item.
- README with GIFs recorded by [vhs](https://github.com/charmbracelet/vhs).

---

## 14. Roadmap (after v1)

Each item becomes a new main-menu entry and catalog family, reusing the safety engine, the TUI components and elevation.

1. **`purge`**: project build artifacts.
   - Artifact names: `node_modules`, `target`, `build`, `dist`, `.next`, `.nuxt`, `.venv`, `venv`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.tox`, `.gradle`, `obj`, `bin` (guarded), `Pods`, `DerivedData`, `.dart_tool`, `.zig-cache`, `.terragrunt-cache`.
   - Each needs a sibling marker file (`package.json`, `Cargo.toml`, `pyproject.toml`, `go.mod`, `pom.xml`, `build.gradle*`, `*.csproj`, …).
   - Configurable roots (`~/github`, `~/dev`, `~/Projects`, …), a maximum depth of 6, and projects active in the last 7 days unselected by default.
   - Never touches git-tracked content (checked with `git ls-files`).
2. **`status`**: a live dashboard built on gopsutil.
   - Shows CPU per core, memory and swap, disks, network rates with sparklines, battery, temperatures, top processes, and a health score.
   - Apple Silicon power and thermals via IOKit later.
3. **`uninstall`**: app removal plus leftover discovery.
   - macOS: `.app` bundles, the `~/Library/*` families, bundle-ID matching via `Info.plist`, LaunchAgents.
   - Linux: apt/dnf/pacman, snap and flatpak, plus `~/.config`, `~/.local/share` and `.desktop` files.
   - Windows: the registry `Uninstall` keys, the `UninstallString`, and leftovers in `%APPDATA%`/`%LOCALAPPDATA%`.
4. **`optimize`**: safe maintenance.
   - DNS flush (`dscacheutil`/`resolvectl`/`ipconfig /flushdns`), `fstrim`, font and desktop caches, `updatedb`.
   - Windows: `Optimize-Volume -ReTrim`.
5. **`installer`**: stale installers (`.dmg`, `.pkg`, `.deb`, `.rpm`, `.msi`, `.exe`, `.iso`, `.AppImage`) in Downloads and Desktop.
6. **Self-update**: `lester update`, using the GitHub Releases API, verifying the checksum and swapping the binary atomically. Homebrew tap and Scoop/winget manifests if wanted later.
7. **Analyzer cache, duplicate-file finder, "old Downloads" (90+ days) view.**
8. **Optional move-to-Trash mode** (`--trash`) for the analyzer: NSFileManager `trashItem` via `osascript` on macOS, `gio trash` or the freedesktop spec on Linux, `IFileOperation` on Windows.

---

## 15. Testing and verification

- **Unit:**
  - `safety` table tests and fuzzing
  - `fsutil` size and remove, on temp trees with symlinks, hardlinks, read-only files and nested mounts (Linux CI can create a tmpfs mount)
  - catalog glob expansion against a fake `Env`
  - `units` formatting
- **Golden TUI tests** (`teatest`): the menu, each clean screen and the analyzer at fixed sizes, with fake scanner data.
- **Integration (CI):**
  - Create a fake home in a temp directory with populated `.npm`, `.cache/pip`, `Library/Caches` (mac), `%TEMP%`-like folders (Windows) and so on.
  - Run `lester clean --all-safe --yes --json` with `HOME`/`USERPROFILE`/`LOCALAPPDATA` pointed at it, then check that the right items are gone, that whitelisted and protected items survive, and that the oplog is correct.
  - Run `lester clean --dry-run` and check that nothing changed.
- **Cross-compile job:** all six GOOS/GOARCH pairs build.
- **Manual pre-release checklist**, run on each real machine:
  1. MacBook Air M4: `lester doctor`; `lester clean --dry-run`; real clean of Safe items; a 🔒 item through the sudo prompt; `lester analyze ~` responsiveness; `o` opens Finder.
  2. Windows 11 (and 10) in Windows Terminal and legacy conhost: UAC accept and decline paths, Recycle Bin emptied, locked `%TEMP%` files skipped, Windows Update cache with service restart verified (`sc query wuauserv`), `analyze C:\` as admin.
  3. WSL2 (Ubuntu): WSL detected, `/mnt/c` never scanned or touched, journald skipped when there is no systemd, vhdx hint shown, `wslview` opens.
  4. Linux (Ubuntu, Fedora, Arch in VMs or containers): apt/dnf/pacman cache cleanup, snap revisions, flatpak unused, journald vacuum.
- `make snapshot` (`goreleaser release --snapshot --clean`) builds all artifacts locally before the first tag.

---

## 16. Decisions log
- **Licence:** MIT.
- **`--aggressive` profile:** yes. `lester clean --aggressive` (and `preselect = ["safe","moderate"]` in config) also preselects Moderate items such as Gradle, Maven, Cargo and the Go module cache. Advanced items are never preselected. In the clean TUI, `A` selects all Safe and Moderate items.
- **Windows and WSL boundaries:** `lester.exe` cleans only Windows-side files and never reaches into WSL distros. Inside WSL2, the Linux build of `lester` behaves exactly like it does on any Linux system. The only WSL-specific extras are the `/mnt/*` exclusion and the virtual-disk shrink hint.
