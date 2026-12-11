VERSION ?= $(shell cat VERSION)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/fazledyn/lester/internal/version
EXE     := $(shell go env GOEXE)
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: build test vet cross check-remove snapshot release-check clean
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/lester$(EXE) ./cmd/lester

test:
	go test ./...

vet:
	go vet ./...

# Every deletion must go through internal/fsutil (see PLAN.md §6). The only
# exception is internal/elevate/remove.go, which deletes Lester's own
# temporary plan files.
check-remove:
	@! grep -rnE 'os\.Remove(All)?\(' --include='*.go' internal cmd | grep -v '^internal/fsutil/remove' | grep -v '^internal/elevate/remove.go' | grep -v '_test.go'

cross:
	@for os in darwin linux windows; do for arch in amd64 arm64; do \
		echo "$$os/$$arch"; CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -o /dev/null ./cmd/lester || exit 1; \
	done; done

# Build every release archive into dist/ without publishing anything.
snapshot:
	goreleaser release --snapshot --clean

# Validate .goreleaser.yaml.
release-check:
	goreleaser check

clean:
	rm -rf bin dist
