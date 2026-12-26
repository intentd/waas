<div align="center">
  <img src="./assets/waas.svg" alt="waas" height="64" />

  <p><strong>Software delivery for GitOps that actually lives in Git.</strong></p>

  <p>
    <a href="https://github.com/intentd/waas/actions/workflows/ci.yml"><img src="https://github.com/intentd/waas/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/intentd/waas/releases"><img src="https://img.shields.io/github/v/release/intentd/waas?label=version" alt="Version" /></a>
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
  </p>
</div>

waas delivers your services from CI. It builds, promotes or imports each image, tests, pushes and signs it, then writes its tag to Git.

The platform decides how that happens, once. A service's repository only says when. There is no server or database to run, and waas needs no access to your cluster.

<p align="center">
  <img src="./assets/flow.svg" alt="Plan, then Deliver, then optionally Notify" width="720" />
</p>

## Quick start

You need a container registry to push images to, and a Git repository where waas writes their tags (the GitOps repository).

**1. Describe your services** in the GitOps repository, at `services/services.yaml`:

```yaml
environments:
  - { name: staging, branch: dev, domain: shop-staging, deliver_on: push }
  - { name: production, branch: main, domain: shop }

repositories:
  shop-api: { project: { type: dotnet, version: "9.0.x" } }

services:
  - { repository: shop-api, name: api }
```

A repository's own file in the GitOps repository, such as `services/shop.yaml`, is read (if it exists) before the catalog.

**2. Give the service repository two secrets:** `GIT_TOKEN`, which reads and pushes the GitOps repository, and `ARTIFACT_REGISTRY`, where images go (`ghcr.io/acme`). See [secrets](docs/reference/environment.md#secrets) to read them from Vault or a secret manager.

**3. Add the workflow** to the service repository:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: intentd/waas/.github/workflows/delivery.yml@v0
    with:
      set: gitops.repo=acme/gitops
      registry: ghcr.io              # docker signs in here with the job's token
    permissions:
      id-token: write                # keyless signing, recording deliveries
      contents: read
      packages: write                # ghcr.io
      pull-requests: read            # which pull request a push merged
    secrets: inherit
```

Push to `dev`, and `api` is built and its tag written to `api-shop-staging`. Merge a pull request into `main`, and production takes the image staging built from the same code, without building it again.

Using GitLab or something else? See [other CIs](#other-cis).

> [!TIP]
> - If another system manages a service's tag, set `write: false`. waas will stop after publishing the image.
> - When no service writes, `plan` needs no `GIT_TOKEN` or `ARTIFACT_REGISTRY`, so waas also works as one uniform build, test and publish step.
> - If a GitOps controller such as Argo CD or Flux watches that repository, it syncs the change to your cluster.

## How it works

```console
waas plan -o plan.json
waas deliver --plan plan.json --service api --result results/api.json
waas notify --results results                                           # optional
```

- **[Plan](docs/reference/cli.md#waas-plan)** decides what each service should do: nothing, promote, build or import. It checks configuration, policy and permissions first.
- **[Deliver](docs/reference/cli.md#waas-deliver)** does it, one service at a time: build or copy the image, test, push, sign, attest its SBOM, then write its tag.
- **[Notify](docs/reference/cli.md#waas-notify)** sends one Slack summary of the run.

Each command hands the next a file, so each can run in its own job. Your CI only decides when.

## Configuration

waas is three layers laid on one another, guided by a policy: an **environment** says where things deliver, a **repository** what its services share, and a **service** its own. Each layer sets the same things (`values`, `registry`, `pull_request`, ...) and the one closest to the service wins.

The platform holds how waas runs and where everything goes, in the GitOps repository. A service repository holds only how its own services are made:

| File | Where | Says | Reference |
|---|---|---|---|
| `services.yaml` (catalog) | GitOps repository | which services each repository may deliver, where each goes and how it is written; the environments, branches and policy | [services file](docs/reference/services-file.md) |
| `waas.yaml` | GitOps repository | how waas runs: where images go, signing, dashboards | [`waas.yaml`](docs/reference/waas-file.md) |
| `services.yaml` (a block) | each service repository | how its services are built and tested: `project`, `build`, `tests`, `needs` | [a repository's block](docs/reference/services-file.md#a-repositorys-block) |

A repository has no `waas.yaml`, and it can't say where it delivers: that is on its entry in the catalog, which the platform reviews. To add a service, the platform registers it; the repository describes it. To change how every service delivers, change it once.

For many repositories, keep your own copy of the workflow in the GitOps repository and have each service repository call it. [`examples/acme`](examples/acme/) is a complete setup.

## Check a pull request

waas can build and test every service in a repository when a pull request is opened. It plans against the pull request's target branch and runs the same tests, build and image scan as a delivery, but publishes nothing.

### 1. GitHub Actions

```yaml
on: pull_request

jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - uses: intentd/waas/templates/github/build@v0
        with:
          set: gitops.repo=acme/gitops
        env:
          GIT_TOKEN: "${{ secrets.GIT_TOKEN }}"
```

The token needs read access to the GitOps repository. The job needs no credentials that can publish: a pull request's build runs code from the pull request.

### 2. Anywhere else

You can run the same commands in any CI system or locally:

```console
waas plan --build --branch main -o plan.json
waas build --plan plan.json --service api
```

Here, `main` is the pull request's target branch. Run `waas build` for each service in the repository.

It needs Docker, Trivy if the policy scans images, and read access to the GitOps repository. If the services file is in the repository or a local checkout (`--gitops-dir`), no credentials are needed.

See [`waas build`](docs/reference/cli.md#waas-build).

### Delivery order

In a monorepo, a service can wait for others to be published:

```yaml
services:
  - { repository: shop, name: api }
  - { repository: shop, name: storefront, needs: [api] }
```

Both build in parallel. `storefront`'s tag is written only after `api`'s. This orders writes to Git, not rollouts: it doesn't wait for `api` to be healthy. See [delivery dependencies](docs/reference/services-file.md#delivery-dependencies).

### Policy

The platform can set rules that a service can't override: allowed or blocked base images, digest pinning, image scanning, blackout dates and delivery windows, including one-off windows on given dates. Each rule warns or denies. Exceptions are the platform's to give, and they expire. See [policy](docs/reference/services-file.md#policy).

## Other CIs

**GitLab CI/CD.** Include the template:

```yaml
# .gitlab-ci.yml
workflow:
  rules:
    - if: $CI_COMMIT_BRANCH == "main" || $CI_COMMIT_BRANCH == "dev"
include:
  - remote: https://raw.githubusercontent.com/intentd/waas/v0/templates/gitlab/delivery.yml
variables:
  WAAS_SET: gitops.repo=acme/gitops   # where the GitOps repository is
```

[`examples/gitlab`](examples/gitlab/) is a complete project.

**Anywhere else,** including your laptop ([`examples/plain`](examples/plain/deliver.sh)):

```sh
curl -fsSL https://raw.githubusercontent.com/intentd/waas/v0/install.sh | sh
set -- --set gitops.repo=acme/gitops
waas plan "$@" --output plan.json
jq -r '.services[] | select(.action != "unchanged") | .name' plan.json |
  xargs -P "$(jq '.services | length' plan.json)" -I{} \
    waas deliver "$@" --plan plan.json --service {} --result results/{}.json
waas notify --results results
```

Deliveries run in parallel, so a service with `needs` can't block the one it is waiting for.

The installer verifies what it downloads, and needs curl and cosign. You can also take a binary from the [releases](https://github.com/intentd/waas/releases). waas uses Docker's credentials, so sign in to your registry first.

To check your work without delivering:

```console
waas validate services/services                                                  # every problem, at once
waas plan --branch dev --set services.file=services/shop --gitops-dir ../gitops  # what a push to dev would change
```

## Why not something you already have?

**Your own pipeline.** Pick the environment, build, push, change one tag, retry on a conflict. Then every repository gets a copy, and the copies drift. Move to a new CI, you write it again. waas is that pipeline written once, as a tested Go program instead of shell in YAML.

**An image updater** (Argo CD Image Updater, Flux's image automation). It writes new tags from a registry back to Git. It doesn't build or test the image, or promote what staging already runs.

**A delivery platform.** waas adds no service to run or database to maintain, and writes only the image fields. Your charts, controller and registry stay yours.

## What waas won't do

- **Roll out or check health.** Your controller and cluster do that.
- **Review or merge.** waas can open a pull request; your forge handles approval.
- **Validate your pull requests.** That's each repository's CI - [waas build](#check-a-pull-request) can be a job in it.
- **Touch the rest of your values.**
- **Sign in for you.** Your platform signs in to its registry.

## Status

waas is before 1.0: fields and flags may change between minor versions, and the release notes list every breaking change. Pin `@v0` to follow the latest v0 release, or pin an exact version.

## Contributing

waas grows from what deliveries taught the hard way. A fix with a test that shows the case is the best contribution. Decisions belong in the CLI, in Go; the workflows only call it. See [CONTRIBUTING.md](CONTRIBUTING.md) and [Developing waas](docs/develop.md).

## Security

Report a vulnerability privately: see [SECURITY.md](SECURITY.md). [The security model](docs/security.md) says what waas holds, what a repository can and can't do, and where the boundary is.

## License

[Apache 2.0](LICENSE).
