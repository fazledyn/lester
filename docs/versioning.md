# Versioning

Lester follows [Semantic Versioning](https://semver.org): `MAJOR.MINOR.PATCH`.

## Where the version lives

| Place | Role |
|---|---|
| `VERSION` (repo root) | **Single source of truth**, e.g. `0.1.2`. Plain text; a trailing newline is optional. |
| Git tag `vX.Y.Z` | Must equal `v` + `VERSION`. The release workflow fails otherwise. |
| `internal/version/version.go` | Default `Version = "0.1.0-dev"` for unstamped builds. **Do not edit it on release**: real builds are stamped through ldflags. |

Builds are stamped like this:

| Build | `lester version` shows |
|---|---|
| `make build` | Contents of `VERSION`, the short commit and the UTC build date |
| Release (GoReleaser, from a tag) | The tag version, e.g. `0.1.2`, plus commit and date |
| `make snapshot` | `X.Y.Z-SNAPSHOT-<commit>` (the next patch after the last tag) |
| `go build` / `go run` | `0.1.0-dev`, plus the commit from Go's embedded VCS info |
| `go install …@vX.Y.Z` | `X.Y.Z`, read from the module version. Pseudo-versions and `+dirty` builds are ignored. |

The ldflags variables are `github.com/fazledyn/lester/internal/version.{Version,Commit,Date}`. The Makefile and `.goreleaser.yaml` both set them.

## Choosing the next version

While Lester is `0.x`:

- **PATCH** (`0.1.2` → `0.1.3`): bug fixes, catalog path fixes, docs, CI and packaging changes.
- **MINOR** (`0.1.x` → `0.2.0`): new commands or features, new catalog targets, and behaviour changes users will notice. Also any breaking change to CLI flags, exit codes, JSON output, target IDs or config keys; call it out in the release notes.
- **1.0.0**: once the CLI, JSON output, target IDs and config format are declared stable. After that, breaking changes need a MAJOR bump.

Pre-releases use a suffix, `X.Y.Z-rc.N` (e.g. `0.2.0-rc.1`). GoReleaser marks them as pre-releases automatically (`prerelease: auto`).

## Rules

1. **Change `VERSION` in its own commit**, with the message `Bump version to X.Y.Z`. Then tag that commit: `git tag -a vX.Y.Z -m "Lester X.Y.Z"`.
2. **Never move, re-use or delete a tag that was pushed**, even when its release failed. Fix the problem, then bump the patch version and tag again.
3. **Tags are annotated and start with `v`.** No other tag formats; the workflow triggers on `v*`.
4. **Between releases, `VERSION` keeps the last released version.** There is no `-dev` suffix in the file. Development builds are recognisable by their commit.

## History

| Tag | Outcome |
|---|---|
| `v0.1.0` | Release run failed: tests failed on Windows. No release. The tag is kept, per rule 2. |
| `v0.1.1` | Draft built with `.tar.gz` and `.zip` archives. The draft was deleted when we switched to bare binaries. The tag is kept. |
| `v0.1.2` | First release with bare binaries named `lester-<os>-<arch>`. |
