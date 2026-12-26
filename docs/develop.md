# Developing waas

## Repository layout

| Path | Contents |
|---|---|
| `templates/` | One folder per CI waas supports natively |
| `templates/github/` | GitHub's actions: `plan`, `build`, `deliver` and `notify`, each a call of the CLI, and `setup-waas`, which installs it |
| `templates/gitlab/` | The GitLab CI/CD template: `delivery.yml` (included by clients) and `deliver.yml` (the child pipeline's jobs) |
| `.github/workflows/` | The reusable workflow, `delivery.yml`, which must live here for GitHub to call it; it uses `templates/github`. And waas's own CI |
| `cmd/`, `internal/`, `Makefile` | The `waas` CLI and its build; every decision is in `internal/`, with tests, and `cmd/` only reads flags |
| `e2e/` | The end-to-end test: the `waas` binary plans, delivers, promotes and notifies, as a CI runs it |
| `install.sh`, `hack/release.sh` | Installing the CLI anywhere; making a release |
| `docs/` | `reference/` (the services file, the environment, the outputs), [the security model](security.md) and this page |
| `examples/` | A minimal setup, GitLab and plain-shell deliveries, and a real platform's workflow and catalog |
| `assets/` | The logo, `waas.svg` |

## Building and releasing

The `Makefile` runs what CI runs:

| Target | Does |
|---|---|
| `make check` | `gofmt`, `go vet` and the tests: what a pull request must pass |
| `make e2e` | The end-to-end test, against a registry and a GitOps repository of its own; needs git and Docker, and pulls .NET's SDK image; with jig installed, a test runs in a kind cluster too |
| `make build` | `bin/waas` for this machine |
| `make dist` | The release binaries and `checksums.txt`, in `dist/` |
| `make vuln` | Fails on a known vulnerability: govulncheck on the CLI's Go code |
| `make release VERSION=v1.2.3` | The release commit and tag, every reference pinned (below) |

To release, run `make release VERSION=v1.2.3` on an up-to-date `main`, push the tag it prints (`git push origin v1.2.3`), and once the release is published, the major tag (`git push -f origin v1`).

- On `main`, waas refers to its own workflows, actions and files at `@main`. `make release` writes a commit off `main` in which every one of those references, and every raw URL of `main` (the GitLab template, `install.sh`), names `v1.2.3`, and tags it. Everything a release runs is that release: pinning `@v1.2.3` pins all of it. The tag is never moved.
- Pushing the tag runs the `Release` workflow, one job per thing it makes: `check`, `binaries` (the CLI, its checksums signed with cosign, keyless, the workflow's GitHub identity), and last `release`, the GitHub Release. A job that fails is re-run alone (Re-run failed jobs); each can run again safely.
- `make release` also moves the major tag (`v1`) to the release, locally; push it once the release is published, so `@v1` never points at a release without its CLI. The workflow can't move it: a release commit changes workflow files, which its token may not push.
- `setup-waas` installs the CLI that goes with the ref it runs at: a release's own binary at `@v1.2.3`, the latest release at `@v1`, and at `@main` (or any branch or commit) it builds the CLI from its own checkout, so templates and CLI always match.

To add a project type, implement `build.Project` in `internal/build` (its build commands, artifacts, image build arguments and toolchain), return it from `build.New` for that `project.type`, and give its toolchain image and default version in `toolchains`.
