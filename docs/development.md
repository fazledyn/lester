# Development

Start here if you are new to the code, human or AI agent. [`PLAN.md`](../PLAN.md) holds the original design. This page records how the code actually works today, and the rules that keep it safe.

## What Lester is

A single Go binary (`lester`) that reclaims disk space on macOS, Linux, WSL2 and Windows.

- `lester clean`: finds caches, logs, trash and dev/package caches, then deletes the ones the user selects.
- `lester analyze`: an ncdu-style disk explorer that can delete what you mark.
- `lester` with no arguments opens a Bubble Tea main menu.
- Other commands: `targets`, `doctor`, `version`, and a hidden `__exec-plan` (the elevated helper).

**Deletion is permanent.** Safety is the main design constraint; see [Safety rules](#safety-rules).

## Toolchain

- **Go 1.25.** `go.mod` says `go 1.25.0` and must stay that way. Always build with `GOTOOLCHAIN=local`.
- **Pinned dependencies.** Newer releases need Go 1.26, so these stay pinned. Check the module proxy's `.mod` file before upgrading any of them:
  - `charm.land/bubbletea/v2 v2.0.9`
  - `charm.land/lipgloss/v2 v2.0.6`
  - `golang.org/x/sys v0.47.0`
  - `golang.org/x/term v0.45.0`
- **CGO is off** (`CGO_ENABLED=0`), so every binary is static.
- **Platform code** is split with file suffixes (`_darwin`, `_linux`, `_windows`, `_unix`). WSL is decided at runtime inside the Linux build.
- **Catalog entries** for every OS compile on every OS and are filtered at runtime.

```sh
make build          # bin/lester (stamped with VERSION, commit, date)
make test           # go test ./...
make vet
make check-remove   # fails if os.Remove/RemoveAll is used outside the allowed files
make cross          # builds darwin/linux/windows x amd64/arm64
make snapshot       # full local release build into dist/ (needs goreleaser)
```

Before every commit, run:

```sh
GOTOOLCHAIN=local go vet ./... && GOOS=linux go vet ./... && GOOS=windows go vet ./...
GOTOOLCHAIN=local go test -race ./...
make cross check-remove
```

Also compile the tests for the other OSes, because the macOS run skips Linux- and Windows-only tests:

```sh
for o in linux windows; do for p in $(go list ./internal/...); do
  GOOS=$o go test -c -o /dev/null $p || echo "FAIL $o $p"; done; done
```

CI runs the tests on Ubuntu, macOS and Windows, but only for release tags (see [release.md](release.md)).

## Layout

| Package | Role |
|---|---|
| `cmd/lester` | `main`: calls `cli.Execute()` |
| `internal/cli` | Cobra commands, flags, exit codes, the plain-text and JSON output, and the decision to use the TUI |
| `internal/tui` | Bubble Tea UI: app shell with a screen stack, the menu, and the clean and analyze screens |
| `internal/catalog` | Declarative cleanup targets (`common.go`, `browsers.go`, `macos.go`, `linux.go`, `windows.go`, `wsl.go`) |
| `internal/cleaner` | Resolves target globs, sizes in parallel, preselects, cleans, and batches admin items into one elevation |
| `internal/safety` | `Guard.Validate`: the single gate in front of every deletion; also the whitelist |
| `internal/fsutil` | `SafeRemove` (the **only** deleter), `DirSize` and stat helpers |
| `internal/elevate` | Plan and result files and the hardened helper side (sudo / UAC) |
| `internal/analyzer` | Parallel tree scanner, top files, delete/detach/adopt, disk usage |
| `internal/platform` | OS, WSL and distro detection, path expansion, Lester's directories, "reveal in file manager" |
| `internal/config`, `oplog`, `version`, `units`, `termcap`, `sysops` | Config TOML, operation log, build info, byte formatting, Windows VT mode, Windows recycle bin and services |

Exit codes: `0` ok, `1` error, `2` usage, `3` some items failed, `4` aborted or interrupted.

## Safety rules

Do not weaken any of these without a discussion.

1. **One deleter.**
   - Only `fsutil.SafeRemove` deletes files. `make check-remove` enforces this.
   - The one exception is `internal/elevate/remove.go`, which deletes Lester's own plan and result files.
2. **Validate first.** `safety.Guard.Validate(path, allowedRoot)` refuses all of these:
   - bad syntax and bare roots;
   - per-OS deny lists, unless an entry is explicitly allowed;
   - protected user data (`~/.ssh`, keychains, …) and standard folders;
   - whitelist matches (the whitelist fails closed);
   - paths whose resolved ancestors escape the allowed root;
   - mount points;
   - **any folder that contains** protected data or a deny-listed location.
3. **The walk never re-resolves names.**
   - `SafeRemove` walks with `os.Root` directory handles. Each subdirectory is checked with `os.SameFile` against what was examined, so a directory swapped for a symlink or junction mid-walk is refused.
   - Links are removed as links and never followed.
   - The walk never crosses devices. Sockets, pipes and devices are kept.
   - With `OlderThan`, both files *and* directories must be old.
4. **Elevated helper (`__exec-plan`).**
   - The parent passes `--dir <state dir> --run <id>`. The plan holds only catalog IDs plus the user's settings and whitelist patterns.
   - `elevate.OpenHelper` requires a state folder owned by the invoking user that others cannot write to.
   - Plan and result files are opened through `os.Root`, then checked for identity, a single hard link and the right owner. Nothing is written until those checks pass.
   - The helper reads no other user files. It returns its log lines in the result, and the parent appends them.
   - Ages are clamped to at least 1 day.
5. **Ownership.**
   - Broad "everything else" targets (`Generic`) and outer targets never take a folder that belongs to another target. This holds even when that target was filtered out by `--only`, `--category` or `disabled_targets`.
   - `cleaner.Engine.Claim` holds every target for the machine.
6. **Running apps.** Targets that list `Processes` are left unselected while those processes run.
7. **Extreme items need their own confirmation.**
   - `Risk: Extreme` items remove things that are not caches: Docker's whole build cache, and stopped containers with their logs.
   - `cleaner.Engine.Clean` skips them (`SKIPPED`, "extreme item not confirmed") unless `ExtremeConfirmed` is set.
   - The TUI sets it on the Extreme page that follows Review; the plain CLI sets it after a second y/N prompt, or for `--yes` only when `--extreme` is given too.
   - Targets with a `List` func show every entry (each container) on that page, and their `Run` acts only on those confirmed entries (`Env.Items`), never on whatever exists at run time.

### Rules for AI agents working here

- **Never run a real deletion on the user's machine.**
  - Use `--dry-run`, or test against temp folders and the scratchpad.
  - Do not run `lester clean` without `--dry-run`, never pass `--yes`, and do not run `sudo` or `__exec-plan` yourself.
  - The user runs real admin tests with `! ./bin/lester …`.
- **Don't change the repository without being asked.** Do not commit, push, tag, create releases or delete them unless the user asks.
- **Commit messages** are one simple line, with no co-author trailer.
- **Don't share the user's details.** Never send personal details to external services.

## Catalog conventions (`catalog.Target`)

- `ID` is `area.name` (`dev.npm`, `mac.user-caches`, `win.temp`). Changing an ID breaks users' `--only` and `disabled_targets`.
- `Risk`:
  - `Safe` is preselected.
  - `Moderate` is preselected only with `--aggressive` or `preselect = ["safe","moderate"]`.
  - `Advanced` is never preselected.
  - `Extreme` is preselected only with `--extreme`, and always needs the separate confirmation (Safety rule 7).
- Flags:
  - `Root`: needs admin rights.
  - `Hint`: shown, never cleaned.
  - `Generic`: the "everything else" sweep.
  - `CmdOnly`: only the tool's own command cleans it.
  - `UpTo`: the size is an upper bound, shown as `≤` and "up to".
- `Paths` is keyed by `"*"` or a GOOS, and uses doublestar globs.
  - Expansion: `~` everywhere, `$VAR` everywhere (XDG defaults are filled in), `%VAR%` **only on Windows**.
  - A pattern whose variable is unset is skipped.
- `Exclude` takes plain prefixes or globs. `OlderThan` adds an age filter.
- Never target user data: browser profiles, JetBrains `LocalHistory`, Docker volumes, Chrome Service Worker data (still to be downgraded to Moderate).

## TUI architecture (`internal/tui`)

- **Screen stack.** `app` holds a stack of `screen`s (`Init`, `Update`, `View(w,h)`, `Title`, `Keys`). Push and pop happen through `pushMsg` and `popMsg`. Popping the last screen quits; it does not empty the stack.
- **Owned messages.** Every command a screen returns is wrapped (`wrap`) so that its messages come back as `ownedMsg{owner,…}`. They are delivered only to that screen, and dropped if it has closed. Bubble Tea's own messages pass through unwrapped.
- **Background work.** Long jobs run in goroutines and send messages on a channel. `drain(ch)` turns each message into a `chanMsg` that re-arms itself.
  - Mutate trees and models **only** in `Update`.
  - Goroutines receive copies, such as paths.
- **Ctrl+C.** Screens that implement `busy` (`Busy`, `Stop`) get a graceful ctrl+c: stop after the current file, then quit with exit 4. A second ctrl+c quits immediately.
- **Clean flow.** The phases are scan, select, review, run, done.
  - After each phase change, keys are ignored for 400 ms (`keysAfter`).
  - A real deletion needs `y`; Enter confirms only in dry runs.
- **Elevation.** `tea.ExecProcess` suspends the UI around `sudo`. On Windows the UAC prompt runs in the background.
- **Tests.** Drive models with `tea.KeyPressMsg` and assert on `ansi.Strip(View())`.
- **Manual checks** run in tmux, with a pause between keys (fast keys read as Alt+key):

  ```sh
  tmux new-session -d -s lt -x 100 -y 30 './bin/lester --dry-run; sleep 30'
  tmux send-keys -t lt 1; sleep 0.3; tmux capture-pane -pt lt
  ```

## Platform notes and known limitations

- **macOS TCC.** Reading Trash and some Library folders needs Full Disk Access; Lester reports that as advice. `/tmp` and `/var` are links into `/private`.
- **Windows hardlinks.** There are no cheap file IDs, so hardlinks are counted once per link. Sizes are high for pnpm stores and `WinSxS`. Tests expect this behaviour on Windows.
- **Windows-only behaviour is untested by hand:** UAC elevation, the Recycle Bin API, and the Windows Update service stop and start. WSL has also not been tested by hand. The macOS sudo path was verified on a real machine.
- **WSL.** `/mnt/<drive>` is deny-listed with a "use lester.exe" message. Journald is skipped without systemd.
- **Tests on Windows.** Tests that use Unix-style paths must `t.Skip` on Windows.

## Backlog

Code review findings not fixed yet:

- **Analyzer flags.** The analyzer TUI ignores `--cross-mounts`, `--depth` and `--top`, and `--files` can only raise the config value. `--debug` and the `[ui] color` setting are unused.
- **Rendering.**
  - The ASCII fallback still uses rounded borders and some arrows.
  - The help screen is cut off at 60×15.
  - The footer is truncated at narrow widths.
  - The delete dialog does not cap its list of protected items.
- **Safety extras.**
  - Windows 8.3 short names and trailing dots or spaces in path names are not checked.
  - Bind mounts on Linux are not detected.
  - Expanded `$HOME` values are not glob-escaped.
  - `{a,b/c}` braces break the whitelist's ancestor check.
- **Smaller issues.**
  - Runtime errors print the usage hint.
  - The `analyze /` example does not mention `--allow-root`.
  - Snap's partial-failure accounting is off.
  - Rescans double-count hardlinks.
  - Windows hardlink IDs.
  - The GitHub Actions versions need updating (Node 20 deprecation warnings).
- **Not built yet:** the `whitelist` and `history` commands, and the roadmap in PLAN.md §14.
