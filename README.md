<p align="center">
  <img src="assets/logo.svg" alt="Lester" width="112">
</p>

# Lester

Lester finds and reclaims disk space on **macOS**, **Linux**, **WSL2** and **Windows**.
It is a single Go binary with an interactive terminal UI.

- **Clean**: caches, logs, trash, browser caches, developer and package-manager caches.
- **Analyze**: explore what is using space under a folder, and delete what you mark.

Nothing is deleted without a preview and a confirmation, and `--dry-run` shows what would happen without changing anything.


## Installation

Requires Go 1.25 or newer.

```sh
go install github.com/fazledyn/lester/cmd/lester@latest
```


## Build

```sh
git clone https://github.com/fazledyn/lester.git
cd lester
make build
```

This produces `bin/lester` (`bin/lester.exe` on Windows). Copy it to a folder on your `PATH` to use it as `lester`.


## Usage

Run `lester` with no arguments to open the interactive menu.

```sh
lester clean --dry-run          # preview what can be cleaned
lester clean                    # choose items, review, then delete
lester clean --all-safe --yes   # clean every Safe item without prompting
lester clean --extreme          # also Docker's whole build cache and stopped containers (confirmed separately)
lester targets                  # everything Lester can clean on this machine

lester analyze                  # your home folder
lester analyze ~/Downloads      # a specific folder
```

Run `lester <command> --help` for every option.


## Why "Lester"?

Lester is inspired by [Mole](https://github.com/tw93/mole) and its Linux port, [Mole for Ubuntu and friends](https://github.com/ccyisafool/mole-for-ubuntu-and-friends). On the command line, both tools are run as `mo`. In the series *Succession*, there is [a scene](https://www.youtube.com/watch?v=sGYjif4P16s) about a man named Lester whom everyone called "Mo". So a tool in the spirit of `mo` became Lester.
