# Examples

## minimal

The smallest setup: a service repository calls waas's workflow, and one services file in the GitOps repository says what each repository delivers.

- [`deliver.yml`](minimal/deliver.yml) is the whole workflow a service repository needs: the GitOps repository, and `ghcr.io` to sign in to.
- [`services/services.yaml`](minimal/services/services.yaml) declares two environments (`dev` to staging, `main` to production), defaults for two repositories, and three services; its [`waas.yaml`](minimal/waas.yaml) signs images keyless. `shop-api` delivers from `develop` instead of `dev`, and its chart takes `image.repository` and `image.tag`, so waas writes both (`values`); `shop-web` keeps the default, the tag alone. [`services/services.json`](minimal/services/services.json) is the same file in JSON; `deliver.yml` names `services.yaml` as the catalog, so the two can sit side by side.

## gitlab

[`.gitlab-ci.yml`](gitlab/.gitlab-ci.yml) delivers `minimal`'s services file from GitLab CI/CD: it includes waas's [GitLab template](../templates/gitlab/delivery.yml) and sets the registry sign-in; its [`waas.yaml`](gitlab/waas.yaml) says where the GitOps repository is. The rest is the services file's.

## plain

[`deliver.sh`](plain/deliver.sh) delivers from any other CI, or a laptop, in plain shell: install the CLI, `waas plan` with the services file from the GitOps repository, a `waas deliver --plan` per service, and one `waas notify` for the run.

## images

[`images`](images/) is a platform repository of two third-party images, Keycloak and the OpenTelemetry collector, delivered through the same pipeline as built services but never built. Each has a Dockerfile of one `FROM`.

- [`dependabot.yml`](images/.github/dependabot.yml) opens a pull request into `intake` for each new release. A merge into `intake` delivers nothing: no environment takes that branch. It's where versions are checked and accepted, with the team's own CI on those pull requests if it likes.
- A pull request from `intake` into `dev` delivers to staging, and from `dev` into `main` to production ([`deliver.yml`](images/.github/workflows/deliver.yml)). The images are scanned, copied into the registry, signed, and their tags written.
- [`gitops/services.yaml`](images/gitops/services.yaml) is the GitOps catalog's part for them: `image: true` on each, and, on Keycloak, `verify`: how the vendor's own signature is checked before the image is imported, for a vendor that signs. Production promotes the copy staging runs when the tag is the same.

## acme

Acme runs about twenty services from twelve repositories: a .NET monorepo with three services, an Nx monorepo with eight frontends, and a repository per service for the rest. Every one delivers the same way, and none of them carries delivery logic.

**The GitOps repository owns the workflow.** `acme/gitops` keeps its own copy of waas's workflow, [`delivery.yml`](acme/delivery.yml), with the organization's defaults: its GitOps repository, its dashboards (Argo CD, one application per values file, and where deliveries are recorded, in its `waas.yaml`), its secrets, read from Vault into the jobs' environment with Vault's own action, and its sign-in to Google's Artifact Registry with Workload Identity (variables, not secrets). It calls waas's actions. Changing how Acme delivers is a change in one place.

**Every service repository has the same few lines.** [`deliver.yml`](acme/deliver.yml) calls `acme/gitops`'s workflow at its `v1` tag and passes no inputs, since the catalog says what the repository delivers. The monorepo and the single-service repositories carry the identical file.

**One catalog describes every service.** [`services/services.json`](acme/services/services.json) lists each service under its repository. Its `requires` and `notes` are optional, for the people reading the file; waas doesn't act on them. A repository with one entry delivers as a single service; one with several delivers them all, in parallel. Shared settings sit once under `repositories`: the .NET monorepo's `project` (its SDK version) and the databases it needs, the frontends' Node version. Each entry adds only what differs: its directory, its Nx project, its own environments.

**Branches pick the environment.** A merge into `dev` delivers to staging, built as `Release`; a merge into `main` delivers to production, built as `Production`. Each environment has its own domain, which completes a service's values key (`api-acme-dev`).

**Production reuses staging's image.** When `main` receives the code staging already runs, production gets staging's image, verified and copied, instead of a new build.

**The chart knows the registry.** The image repository is set once in the values, not per service, so Acme uses the default `values`: waas writes each service's tag alone, at `services.<name>-<domain>.tag`.

**Every image is signed.** Images are signed with a Cloud KMS key, set once in the GitOps repository's [`waas.yaml`](acme/waas.yaml) (`deliver.signing.key`): before an image's tag reaches the GitOps repository, and again when it is promoted. A promotion verifies the source image first. Each signed image also carries its SBOM, attested with the same key. Nothing goes to a public transparency log, and a cluster admission policy can check the same key.

**The platform sets the rules.** The catalog's `policy` holds what every service must meet, and no service repository can change it, since only the GitOps repository's file may hold one ([Policy](../docs/reference/services-file.md#policy)). Images are built from Microsoft's .NET 10 images or nginx 1.x, and scanned with Trivy for critical and high vulnerabilities that have a fix: in production a violation stops the delivery, in staging it warns. Every image must be signed with its SBOM attested (`signing`), so a repository's own `waas.yaml` can't leave signing out. `ledger` is excused from the base images rule until its .NET 8 migration ends, on a date. `payments`' accepted vulnerabilities are in [`services/security/payments.trivyignore`](acme/services/security/payments.trivyignore), in the GitOps repository where the platform team reviews them.

`my-gcp-project` stands in for the real project.
