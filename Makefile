# The waas CLI. The workflows run these targets too, so a check that passes
# here passes in CI.

# Version stamping — reads from git; CI injects the same flags.
GIT_VERSION := $(shell git describe --tags --match 'v*' --always 2>/dev/null || echo "dev")
GIT_COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
GIT_DATE    := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

WAAS_LDFLAGS := -X github.com/intentd/waas/cmd/cli.Version=$(GIT_VERSION) \
               -X github.com/intentd/waas/cmd/cli.Commit=$(GIT_COMMIT) \
               -X github.com/intentd/waas/cmd/cli.Date=$(GIT_DATE)
# The platforms a release ships, as os/arch.
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: check fmt vet test e2e build dist clean release vuln

# check is what a pull request must pass: formatted, vetted, tested.
check: vet test
	@test -z "$$(gofmt -l .)" || { echo "not formatted (run make fmt):"; gofmt -l .; exit 1; }

fmt:
	gofmt -w .

vet: fmt
	go vet ./...

test: fmt
	go test ./...

cover: fmt
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

coverage: fmt
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

# e2e delivers with the waas binary, as a CI does: plan, deliver, promote,
# notify, against a registry and GitOps repository of its own. It needs git
# and Docker; with jig installed, a test runs in its cluster too.
e2e: fmt
	go test -tags e2e -count=1 -v ./e2e/

# build puts waas for this machine in bin/.
build: fmt
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(WAAS_LDFLAGS)" -o bin/waas ./cmd/waas
	@echo "✅ waas built: successfully"

# dist builds the release binaries, waas_<os>_<arch>, and their checksums.
dist: clean
	@mkdir -p dist
	@for target in $(PLATFORMS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		echo "waas_$${os}_$${arch}"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w $(WAAS_LDFLAGS)" \
			-o "dist/waas_$${os}_$${arch}" ./cmd/waas || exit 1; \
	done
	cd dist && sha256sum waas_* > checksums.txt

clean:
	rm -rf bin dist

# vuln fails on a known vulnerability in the CLI: govulncheck on its Go
# code, which reports only what the code can reach (the standard library of
# the Go that builds it included).
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
vuln: fmt
	$(GOVULNCHECK) ./cmd/waas/...

check: vuln test e2e

# release tags VERSION (vX.Y.Z) on a commit off main whose references to
# waas's own workflows, actions and files pin VERSION; pushing the tag
# releases it. See hack/release.sh.
release:
	@sh hack/release.sh "$(VERSION)"
