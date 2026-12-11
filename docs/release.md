# Releasing

Releases are built by GitHub Actions with [GoReleaser](https://goreleaser.com). Pushing a `v*` tag is the only trigger: ordinary pushes build nothing. Version rules are in [versioning.md](versioning.md).

## Files

| File | Role |
|---|---|
| `.goreleaser.yaml` | What to build, how to name it, checksums, changelog; releases start as **drafts** |
| `.github/workflows/release.yml` | Runs on `v*` tags: tests on 3 OSes, then version and safety checks, then GoReleaser |
| `Makefile` | `make snapshot` (local full build), `make release-check` (validate config) |

## Release assets

The release contains **bare binaries only**, with no archives and no version in the name. As a result, `https://github.com/fazledyn/lester/releases/latest/download/<name>` always points to the newest build.

| OS | amd64 | arm64 |
|---|---|---|
| macOS | `lester-mac-amd64` | `lester-mac-arm64` |
| Linux | `lester-linux-amd64` | `lester-linux-arm64` |
| Windows | `lester-win-amd64.exe` | `lester-win-arm64.exe` |

There is also `checksums.txt`, with a SHA-256 for each binary. The naming pattern is `lester-<os>-<arch>[.exe]`:

- OS short names are `mac`, `linux` and `win`.
- Architectures use Go's names, `amd64` and `arm64`.

The mapping lives in the `archives.name_template` of `.goreleaser.yaml`. If you add a platform, extend that template and update this table.

All builds use `CGO_ENABLED=0`, `-trimpath` and `-s -w`. They are reproducible: `mod_timestamp` is the commit time.

## How to cut a release

1. **Make sure `master` is green locally:**
   ```sh
   GOTOOLCHAIN=local go test ./... && make check-remove && make release-check
   make snapshot      # optional: builds every binary into dist/, publishes nothing
   ```
2. **Bump the version** (see versioning.md):
   ```sh
   printf '0.1.3' > VERSION
   git commit -am "Bump version to 0.1.3"
   git tag -a v0.1.3 -m "Lester 0.1.3"
   git push origin master
   git push origin v0.1.3
   ```
3. **Watch the run** in the Actions tab, or with `gh run watch <run-id> -R fazledyn/lester`. The jobs:
   - `Test (ubuntu-latest | macos-latest | windows-latest)`: `go vet` and `go test`.
   - `Version and safety checks`: the tag must equal `VERSION`, and `make check-remove` must pass.
   - `Build and draft release`: runs only if all of the above pass.
4. **Review the draft** under Releases. Check the changelog (generated from commit titles) and that the binaries are there. Spot-check one download:
   ```sh
   gh release download v0.1.3 -R fazledyn/lester -p lester-mac-arm64 -p checksums.txt
   shasum -a 256 -c checksums.txt --ignore-missing && chmod +x lester-mac-arm64 && ./lester-mac-arm64 version
   ```
5. **Publish the draft** on GitHub. Publishing is always done by a person.

## When a release run fails

- **Nothing is published.** The build job only runs after the tests and checks pass.
- **Don't move the tag.** Fix the problem on `master`, bump the patch version, and tag again (versioning.md, rule 2).
- **Failing logs:** `gh run view <run-id> -R fazledyn/lester --log-failed`.
- **Windows test failures** usually come from tests that use Unix-style paths, or that rely on hardlink deduplication. Skip those tests on Windows, or make them OS-aware.

## Rules

- AI agents must not create, push or delete tags or releases unless the user asks.
- Keep releases as drafts (`release.draft: true`). Never publish automatically.
- The workflow's `GITHUB_TOKEN` has `contents: write` only in the release job. Everything else is read-only.
- CI uses Go `1.25.x`, the latest patch of the version in `go.mod`.

## Notes for users of the binaries

- **macOS and Linux:** after a browser download, run `chmod +x lester-*`. The macOS binaries are not signed, so also run `xattr -d com.apple.quarantine lester-mac-*`. Downloading with `curl` or `gh` avoids the quarantine flag.
- **Windows:** the `.exe` runs directly. SmartScreen may warn, because it is unsigned.
- **Not done yet:** code signing and notarization, a Homebrew tap, Scoop and winget manifests, an install script, and a CI workflow for every push.
