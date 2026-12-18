 <div align="center">
  <img src="./assets/waas.svg" alt="waas" height="64" />

  <p><strong>Software delivery for GitOps that actually lives in Git</strong></p>

  <p>
    <a href="https://github.com/intentd/waas/actions/workflows/ci.yml"><img src="https://github.com/intentd/waas/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/intentd/waas/releases"><img src="https://img.shields.io/github/v/release/intentd/waas?label=version" alt="Version" /></a>
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
  </p>
</div>

waas is a Git-native software delivery system for GitOps. It puts the platform in control of how services are built, imported, promoted and delivered, while application repositories only authorise delivery.

A service's repository doesn't own its delivery: the platform does. The platform defines the services catalog, delivery configuration and policy. waas plans and executes delivery in CI, recording the result in GitOps for Argo CD or Flux to reconcile.

waas lives in Git and runs wherever your CI runs. It has no server or database, needs no access to your cluster, and uses the credentials supplied by your CI environment.

## Plan, deliver, notify

waas is one program, the `waas` CLI, and delivering is two commands, or three:

```console
waas plan -o plan.json
waas deliver --plan plan.json --service api --result results/api.json
waas notify --results results                                           # optional
```

Each command hands the next a file, so each can run in its own job, on its own machine: `plan` writes `plan.json`; each `deliver`, one per service, reads it and writes its result into `results/`; `notify` reads `results/` and sends one notice for the run.

<p align="center">
  <img src="./assets/flow.svg" alt="Plan, then Deliver, then optionally Notify" width="720" />
</p>

- **Plan.** Resolves what each service should do: remain unchanged, promote an existing image, build a new one, or import the image it's given. Checks configuration, delivery rules and permissions before anything runs. [See more](docs/reference/cli.md#waas-plan)
- **Deliver.** Executes one service's plan. Promotes, builds or imports, tests, pushes and signs the image, attests its SBOM, then updates its image reference in GitOps, unless the service says something else writes it. [See more](docs/reference/cli.md#waas-deliver)
- **Notify.** Optionally sends one Slack summary of the run, including changed and failed services. [See more](docs/reference/cli.md#waas-notify)

A plan is a decision. A delivery carries it out. The GitOps change is the result. The GitHub workflow, the GitLab template and a shell loop all run these same commands; your CI only decides when.

## A service's repository authorises

Every service repository has the same workflow, calling those commands. It says when the platform is called and what it may do on the repository's behalf, and nothing about how delivery works:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: acme/gitops/.github/workflows/delivery.yml@v1
    permissions:
      id-token: write
      contents: read
      pull-requests: read
    secrets: inherit
```

Merge a pull request, and its services ship. The developer doesn't need to know where they go, how the image is built, signed or promoted, or where in the GitOps repository its tag lives.

## The platform says the rest, once

Two files in the GitOps repository decide all of that. The services file says what each repository delivers, and how:

```yaml
# services.yaml
metadata:
  environments:
    - { name: staging, branch: dev, domain: shop-staging, deliver_on: push }
    - { name: production, branch: main, domain: shop }

repositories:
  shop-api: { project: { type: dotnet, version: "9.0.x" } }

services:
  - repository: shop-api
    name: api
    project: { run: dotnet restore src/Api }   # instead of the type's dotnet restore at the root
```

Push to `shop-api`'s `dev` branch, and `api` is built and its tag written to `api-shop-staging` in the GitOps repository. Merge a pull request into `main`, and production takes the image staging built from the same code rather than building again. To add a service, add an entry; to change how every service delivers, change the file once. [The services file reference](docs/reference/services-file.md) has every field.

`waas.yaml` says how waas runs: where the services file is, where images go, how deliveries run. Each field stands for a flag, so every repository's workflow passes nothing:

```yaml
# waas.yaml
services: { dir: services, catalog: services }
registry: europe-docker.pkg.dev/acme/images
dashboards:
  gitops: { name: Argo CD, url: "https://argocd.acme.dev/applications/argocd/{app}-{environment}" }
  deliveries: { name: Grafana, url: https://metrics.acme.dev/deliveries }
```

A repository can keep a `waas.yaml` of its own, laid over the platform's: where the GitOps repository is (`gitops: { repo: acme/gitops }`, which only a repository's own file can say, since it's read before the GitOps repository), whether it delivers one service. `waas plan` and `waas deliver` read what they need from it (`-f` names another), and a flag given wins over both. [The `waas.yaml` reference](docs/reference/waas-file.md) has every field.

The services file can also hold the platform's `policy`: rules a service can't override, such as the base images a Dockerfile may build from. `plan` checks them before anything is built. Each rule warns or denies, and one denial stops the run. Only the platform excuses a service, with an exception that expires. [Policy](docs/reference/services-file.md#policy) has the rules.

## Quick start

You need a GitOps repository, a GitOps controller watching it, and a container registry.

**1. Write the services file** in the GitOps repository, at `services/services.yaml`: the environments, and what each repository delivers ([the reference](docs/reference/services-file.md); [`examples`](examples/) has complete files). At the repository's root, `waas.yaml` says where it is: `services: { dir: services, catalog: services }` as shown above.

**2. Give the service repository two secrets:** `GIT_TOKEN`, a token that reads and pushes the GitOps repository, and `ARTIFACT_REGISTRY`, where images go (`ghcr.io/acme`). Kept in Vault or a cloud's secret manager, your CI reads them into the job's environment: see [the environment reference](docs/reference/environment.md#secrets).

**3. Add the workflow** to the service repository:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: intentd/waas/.github/workflows/delivery.yml@v0
    with:
      set: |                         # or the repository's waas.yaml: gitops: { repo: acme/gitops }
        gitops.repo=acme/gitops
        services.from=gitops
      registry: ghcr.io              # docker signs in here with the job's token
    permissions:
      id-token: write                # keyless signing, recording deliveries
      contents: read
      packages: write                # ghcr.io
      pull-requests: read            # deliver_on: merged asks which pull request a push merged
    secrets: inherit
```

Merge a pull request into `dev`. The run's summary shows the plan, each delivery and the GitOps commit.

**Many repositories?** Keep a copy of the workflow in your GitOps repository, with your organization's defaults and its own registry sign-in, and have every service repository call it, as at the top. [`examples/acme`](examples/acme/) is a complete setup: the copy, signing in to Google's Artifact Registry and reading its secrets from Vault, the catalog for twelve repositories, and the caller.

**GitLab CI/CD.** Include the template, and say where the GitOps repository is in the project's `waas.yaml`:

```yaml
# .gitlab-ci.yml
workflow:
  rules:
    - if: $CI_COMMIT_BRANCH == "main" || $CI_COMMIT_BRANCH == "dev"
include:
  - remote: https://raw.githubusercontent.com/intentd/waas/v0/templates/gitlab/delivery.yml
```

```yaml
# waas.yaml
gitops: { repo: acme/gitops }
services: { from: gitops }
```

A push to `dev` or `main` runs `waas-plan`, then a child pipeline with a `deliver <name>` job per service that changes and one `notify`. [`examples/gitlab`](examples/gitlab/) is a complete project; every variable is in [the environment reference](docs/reference/environment.md#gitlab-variables).

**Anywhere else.** It's one CLI, so any CI or a laptop delivers the same way ([`examples/plain`](examples/plain/deliver.sh)):

```sh
curl -fsSL https://raw.githubusercontent.com/intentd/waas/v0/install.sh | sh
set -- --set gitops.repo=acme/gitops --set services.from=gitops   # or in waas.yaml
waas plan "$@" --output plan.json
for service in $(jq -r '.services[] | select(.action != "unchanged") | .name' plan.json); do
  waas deliver "$@" --plan plan.json --service "$service" --result "results/$service.json"
done
waas notify --results results
```

## Signing in

waas uses Docker's existing credentials. Your CI signs in to the registry before running waas, using whatever method your platform provides. See the [GitHub Actions example](examples/acme/delivery.yml) and [GitLab example](examples/gitlab/.gitlab-ci.yml).

## Why not something you already have?

**Your own pipeline.** Every team that delivers through GitOps writes it: pick the environment from the branch, build, push, clone the GitOps repository, change one tag, retry on a conflict. Then each repository gets a copy, the copies drift, and moving to another CI means writing it all again. waas is that pipeline written once, as a tested Go program instead of shell in YAML.

**An image updater** (Argo CD Image Updater, Flux's image automation). They watch a registry and write new tags back. They don't build or test the image, don't know which branch goes where, and can't tell production to take the image staging already runs instead of building a new one. waas does all of that before the tag is written.

**A delivery platform.** waas adds no service to run and owns nothing but the image fields it writes. Your charts, your controller and your registry stay yours.

## What waas won't do

- **Roll out.** Argo CD or Flux does that; waas writes the tag they read.
- **Validate your pull requests.** That's each repository's own CI.
- **Touch the rest of your values.** Only the service's image fields change, in the one file that holds them.
- **Sign in for you.** Your platform signs in to its registry, as it checks out code.
- **Run your releases.** Approvals, schedules, rollbacks and health checks belong to your forge, your controller and your cluster. waas stays narrow: it delivers to GitOps and stops.

## The CLI on your machine

The pipelines only call `waas`, so you can run the same steps yourself:

```console
waas validate services/services                                                     # everything wrong with the file, at once
waas plan --branch main --merged=false --set services.file=services/shop --offline  # would a direct push to main deliver?
waas plan --branch dev --set services.file=services/shop --gitops-dir ../gitops     # what a push to dev would change
waas deliver --plan plan.json --service api --gitops-dir ../gitops                  # against a local checkout
```

`waas validate` lists everything wrong with a services file and `waas.yaml` at once. [The CLI reference](docs/reference/cli.md) has every command, flag and `--set`.

Install it with `curl -fsSL https://raw.githubusercontent.com/intentd/waas/v0/install.sh | sh` (verified; it needs curl and cosign), or download it from the [releases](https://github.com/intentd/waas/releases).

waas is before 1.0: fields and flags may still change between minor versions, and the release notes list every breaking change. Pin `@v0` to follow the latest v0 release, or pin an exact version.

## Contributing

waas grows from what deliveries taught the hard way. If a push delivered somewhere it shouldn't, or you've written the same pipeline step into a second repository, that's a contribution: a fix with a test that shows the case, or a new option. Decisions belong in the `waas` CLI, in Go, with tests; the workflows only call it. See [Developing waas](docs/develop.md).

## License

[Apache 2.0](LICENSE).
