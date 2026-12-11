# Lester

Lester finds and reclaims disk space on **macOS**, **Linux**, **WSL2** and **Windows**.
It is a single Go binary with an interactive terminal UI and a plain command line for scripts.

- **Clean**: caches, logs, trash, browser caches, developer and package-manager caches (npm, pip, Go, Gradle, Docker, apt, …).
- **Analyze**: explore what is using space under a folder, and delete what you mark.

Deletion is permanent. To keep it safe:
- Nothing is deleted without a preview and a confirmation.
- Every deletion goes through one safety check. It refuses system locations, your credentials and personal folders, and anything you whitelist.
- `--dry-run` shows what would happen without changing anything.


## Installation

Lester needs Go 1.25 or newer to build. Prebuilt binaries will be published on GitHub Releases.

With `go install`:

```sh
go install github.com/fazledyn/lester/cmd/lester@latest
```

Or build it from source (see below).

Check the installation with `lester version` and `lester doctor`.


## Building from source

You need Go 1.25 or newer, Git and `make`.

```sh
git clone https://github.com/fazledyn/lester.git
cd lester
make build
```

This produces a single static binary, `bin/lester` (`bin/lester.exe` on Windows). The build stamps the binary with the version from the `VERSION` file, the Git commit and the build date. Check them with:

```sh
./bin/lester version
```

Run it from the repository:

```sh
./bin/lester                    # interactive menu
./bin/lester clean --dry-run    # preview what can be cleaned
```

Or copy it onto your `PATH` to use it as `lester` anywhere:

```sh
cp bin/lester ~/.local/bin/     # or /usr/local/bin with sudo
```

On Windows, copy `bin\lester.exe` into a folder that is on your `PATH`.

Without `make` (for example on Windows), build with Go directly:

```sh
go build -o bin/lester ./cmd/lester           # macOS, Linux, WSL
go build -o bin/lester.exe ./cmd/lester       # Windows
```

This build has no version stamp: `lester version` reports a development version.

Other Makefile targets:

| Target | What it does |
|---|---|
| `make build` | Build `bin/lester` for this machine |
| `make test` | Run the tests |
| `make vet` | Run `go vet` |
| `make check-remove` | Check that every deletion goes through Lester's safety layer |
| `make cross` | Check that Lester builds for macOS, Linux and Windows on amd64 and arm64 |
| `make clean` | Remove build output |


## Usage

Run `lester` with no arguments to open the interactive menu.

```sh
lester clean --dry-run             # preview what can be cleaned
lester clean                       # choose items, review, then delete
lester clean --all-safe --yes      # clean every Safe item without prompting
lester clean --only dev.npm,dev.pip
lester clean --category browsers,devtools --dry-run
lester targets                     # everything Lester can clean on this machine

lester analyze                     # your home folder
lester analyze ~/Downloads         # a specific folder
lester analyze . --json            # machine-readable output
```

Items that need administrator rights are opt-in. Lester asks for permission only for those items: through `sudo` on macOS, Linux and WSL, or through the UAC prompt on Windows.

Useful flags:

| Flag | Meaning |
|---|---|
| `-n`, `--dry-run` | Show what would happen; change nothing |
| `-y`, `--yes` | Do not ask for confirmation |
| `--json` | Machine-readable output |
| `--plain` | Plain text instead of the interactive screens |
| `--aggressive` | Also select Moderate items (Gradle, Maven, Cargo, …) |
| `--no-elevate` | Skip items that need administrator rights |

Run `lester <command> --help` for every option.

Lester's config folder is shown by `lester doctor`. Lester creates a commented `config.toml` there on first run. To protect paths, add a `whitelist` file in the same folder, with one glob per line.


## Documentation

Implementation notes live in [`docs/`](docs/).


## License

[MIT](LICENSE)


## Why "Lester"?

Lester is inspired by [Mole](https://github.com/tw93/mole) and its Linux port, [Mole for Ubuntu and friends](https://github.com/ccyisafool/mole-for-ubuntu-and-friends). On the command line, both tools are run as `mo`. In the series *Succession*, there is [a scene](https://www.youtube.com/watch?v=sGYjif4P16s) about a man named Lester whom everyone called "Mo". So a tool in the spirit of `mo` became Lester.
