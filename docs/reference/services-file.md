# The services file

A services file is the journey of a service, bounded by a policy: who it is, where it goes, where it lives, what it is, and the rules that guide its delivery. The platform's is in the GitOps repository: a file named as a repository, or a catalog many repositories share. 

A repository says only how its own services are made, in a services file of its own with just a `services` block ([A repository's block](#a-repositorys-block)). A services file is YAML or JSON, by its extension. Where a path is asked for, the extension may be left off: `services` reads whichever of `services.yaml`, `services.yml` and `services.json` exists, and it is an error for more than one to.

```yaml
name: Shop platform                       # optional, for summaries

environments:                             # in promotion order
  - { name: staging, branch: dev, domain: shop-staging, deliver_on: push }
  - { name: production, branch: main, domain: shop }

repositories:
  shop-web: { project: { type: nx, version: "22" } }
  shop-api:
    project: { type: dotnet, version: "9.0.x" }
    values: { image: { repository: image.repository, tag: image.tag } }

services:
  - { repository: shop-web, name: storefront }
  - { repository: shop-web, name: admin, environments: [staging] }
  - repository: shop-api
    name: api
    project: { run: dotnet restore src/Api }
    tests:
      - { name: unit, run: dotnet test }
      - { name: smoke, jig: test/jig.yaml, phase: post_build }
```

`waas validate` checks a file and lists every problem at once: first its shape (a field the file doesn't declare, or a value of the wrong kind, each with the line it is on), then, once that is right, what it says. `plan` and `deliver` check what they read the same way.

The GitOps repository's file may also hold a `policy`: the platform's rules for what may be delivered ([Policy](#policy)).

A field this page doesn't list is refused, so a misspelt one never goes unnoticed. A team's own fields go under `extra`, on an entry or a repository ([Your own fields](#your-own-fields)).

## A repository's block

A service's repository doesn't keep a `waas.yaml`, and its services file has only a `services` block, at its root (`services.yaml`; `services.local` names another). It says how each of its services is made, next to the code, so a new build path or test is one pull request:

```yaml
# shop's services.yaml
services:
  - name: api
    project: { run: dotnet restore src/Api }
    build: { paths: [src/Api] }
    tests:
      - { name: unit, run: dotnet test }
  - { name: storefront, needs: [api] }
```

The platform's file says which services `shop` may deliver, and where each goes:

```yaml
# the GitOps repository's services/services.yaml
services:
  - { repository: shop, name: api, registry: europe-docker.pkg.dev/acme/shop }
  - { repository: shop, name: storefront, environments: [staging] }
```

`defaults` is what every service of the repository has in common, for a monorepo: `project`, `build` and `tests`. A service takes the defaults, then its own over them: `build.paths` add up, so a repository lists the files every service is built from once, and each service its own; `tests` merge by name.

```yaml
defaults:
  build: { paths: [Dockerfile, package.json, libs] }
services:
  - { name: booking, build: { paths: [apps/booking] } }
  - { name: admin, build: { paths: [apps/admin] } }
```

A service is the platform's entry with the repository's laid over it: the platform's `repositories` defaults, then the entry, then the block's `defaults`, then the service's own. What a repository may set is how an image is made: `name`, `project`, `build`, `tests`, `import`, `needs`, `description`, `notes`, `maintainer`, `requires` and `extra`. What the platform sets stays its own, and the repository setting it is an error that says where it belongs: `repository`, `environments`, `values`, `registry`, `pull_request`, `promote` and `write`, and the `environments`, `repositories` and `policy` blocks. A service the platform hasn't registered for the repository is refused, so one repository can't write another's tag. The block is optional: without it the platform's entries deliver as they are. `waas validate` checks it on its own, without the platform's file.

`plan` reads the block of the repository it runs in, and `plan --build` the pull request's. It is read only when the platform's file is in the GitOps repository.

## The file

| Part | Is | Says |
|---|---|---|
| `name`, `description` | identity | what the file is, for summaries and the people who read it; both optional |
| `environments` | where they go | the environments, in promotion order ([Environments](#environments)) |
| `repositories` | where they live | a repository's defaults, laid under its services ([`repositories`](#repositories)) |
| `services` | what they are | how each is built, tested and written ([`services`](#services)) |
| `policy` | the rules that guide delivery | what may and may not be delivered ([Policy](#policy)), in the GitOps repository's file only |

Each of the three layers sets the same things, and the one closest to the service wins: an environment, then a repository, then the service.

## Include

`environments`, `repositories`, `services` and `policy` can each be long, so each can be kept in a file of its own, written inline or as an `include`:

```yaml
# services/services.yaml
name: Acme
environments: { include: environments.yaml }
repositories: { include: repositories.yaml }
services:
  include: [shop/services.yaml, billing/services.yaml]
policy: { include: policy.yaml }
```

```yaml
# services/shop/services.yaml
services:
  - { repository: shop, name: api }
  - { repository: shop, name: web, needs: [api] }
```

- **The path** is from the directory of the file that says it, and stays inside it: no absolute path, no `..`.
- **The included file** has only that section, as the file would, and is YAML or JSON by its extension. A mistake in it is reported with its line in that file.
- **A list of files** is joined in the order given, so each team can keep its own. Lists (`environments`, `services`) go end to end, and for environments that order is the promotion path. Maps (`repositories`, and the rules of `policy`) are merged, and a key in two files is an error naming both. A file listed twice is refused, and so is a service listed twice for a repository, whichever files say it.
- **One or the other:** a section is inline or an include, never both, and an included file doesn't include another.

## Environments

```yaml
environments:
  - { name: staging, branch: dev, domain: shop-staging }
  - { name: production, branch: main, domain: shop }
```

| Field | What it is |
|---|---|
| `name` | the environment, such as `staging` |
| `branch` | the branch that delivers to it; a push to any other branch delivers nothing |
| `domain` | completes each service's values key, `<name>-<domain>` (the name alone when empty) |
| `deliver_on` | which pushes to `branch` deliver: `merged` (the default), `push`, or an object ([Which pushes deliver](#which-pushes-deliver)) |
| `default` | `false`: a service delivers here only when it names this environment in its `environments`; `true` otherwise |
| `values` | where images are written in this environment ([Where the image is written](#where-the-image-is-written)) |
| `registry` | where this environment's images are pushed, over `waas.yaml`'s ([Registry](#registry)) |
| `pull_request` | write this environment's images through pull requests ([Writing through a pull request](#writing-through-a-pull-request)) |

The order is the promotion path: an environment can promote the image the one before it built. A repository whose branches differ maps its own in `repositories.<repository>.branches`, an object of branch to environment (`{ develop: staging, main: production }`); it replaces the file's branches for that repository.

### Which pushes deliver

`deliver_on` delivers the pushes that meet every condition it sets:

- `merged`: only the commit a merged pull request (or GitLab merge request) made. A direct push delivers nothing.
- `message`: only a commit whose message `contains` some text, `starts_with` it, or `matches` a regular expression; every one set must hold.

Two shorthands cover the usual cases: `merged` is `{ merged: true }`, the default, and `push` is `{}`, every push.

```yaml
deliver_on:
  merged: true
  message: { contains: "[deliver]" }
```

The message is checked first, so a push it rules out never asks the forge. Whether a commit is a merged request's is asked of GitHub's API (`$WAAS_GITHUB_TOKEN`; the workflow passes the job's token, and the caller grants `pull-requests: read`) or GitLab's (`$WAAS_GITLAB_TOKEN`). Without one, the commit's message is read: GitHub's `Merge pull request #N` and squashed `title (#N)`, GitLab's `See merge request`. `$WAAS_MERGED` (`true` or `false`) or `plan --merged` says so instead.

## `repositories`

A repository's defaults, an object per repository name. Each of its entries is laid over them: the entry's own fields win, objects such as `project` merge key by key, and `tests` merge by name. `branches` and `values` say where the repository delivers, and aren't laid over the entries.

A repository without a file of its own is looked up in the catalog by its name. One entry delivers as a polyrepo under the entry's `name`; several deliver as a monorepo.

## `services`

One entry per service:

| Field | Default | What it is |
|---|---|---|
| `name` | required | what the service delivers as: its image is `<registry>/<name>-<domain>`, and its values key `<name>-<domain>` |
| `repository` | | the repository it's built from |
| `environments` | every environment without `default: false` | where it delivers |
| `project` | none | how the code is built ([Projects](#projects)) |
| `build.dockerfile` | `Dockerfile` | the Dockerfile |
| `build.target` | the last stage | the Dockerfile stage |
| `build.context` | the root | the build context |
| `build.args` | | build arguments, `KEY: value`; a service's merge over its repository's by key. The same in every environment: an image is promoted as it is, so what differs per environment belongs in the values |
| `build.secrets` | | build secrets, each `{ id, env }` (an environment variable) or `{ id, src }` (a file, from the repository's root), for the Dockerfile's `RUN --mount=type=secret,id=…`; never in the image's history. A service's replace its repository's |
| `build.paths` | none: every run builds | the files its image is built from, from the repository's root, globs allowed and `!` excluding: it's built again only when one of them changed ([Building what changed](#building-what-changed)). A service's add to its repository's |
| `build.policy` | `always` | `if_not_present`, or `{ if_not_present: { scan, tests } }`: take the image this run already pushed, rather than building it again ([Reusing a build](#reusing-a-build)) |
| `import` | `false` | `true`: deliver the image its Dockerfile names, instead of building; `{ verify: … }` also checks the image's own signature first ([Importing an image](#importing-an-image)) |
| `write` | `true` | `false`: push and sign the image only, and write it nowhere ([Writing nothing](#writing-nothing)) |
| `needs` | none | services that must be delivered before this one is written ([Delivery dependencies](#delivery-dependencies)) |
| `registry` | the repository's, else the environment's | where its image is pushed ([Registry](#registry)) |
| `pull_request` | the environment's | write the image through a pull request, not a push ([Writing through a pull request](#writing-through-a-pull-request)); `false` pushes |
| `promote` | the environment before, the same service | where its image is promoted from, or `false` to always build ([Promotion](#promotion)) |
| `tests` | none | the service's tests ([Tests](#tests)) |
| `values` | the environment's | where its image is written |
| `description`, `notes`, `maintainer`, `requires` | | for the people who read the file |
| `extra` | | your own fields ([Your own fields](#your-own-fields)) |

The same service twice for a repository is an error, and so are two services of different repositories that would push the same image or write the same field in an environment they both deliver to: one would overwrite the other's. The same name in two repositories is fine while they differ in an environment, a domain, a registry or their `values`.

A repository's defaults take the same fields as an entry, `name` and `repository` aside, and `branches`.

## Your own fields

`extra` is an object of whatever a team wants to keep with a service: waas never reads it, and doesn't check what is in it.

```yaml
repositories:
  shop: { extra: { team: storefront, tier: 2 } }
services:
  - repository: shop
    name: web
    extra: { tier: 1, oncall: "#shop-oncall" }
```

An entry's `extra` is laid over its repository's key by key, like `project`, and is carried in the plan with the rest of the entry, numbers as written (web's is `{team: storefront, tier: 1, oncall: "#shop-oncall"}`).

## Projects

`project` is what runs before the image is built, in a toolchain image: nothing is installed on the runner, only Docker is needed. A type is a default image and default commands; `run` replaces the commands.

```yaml
project: { type: dotnet, version: "9.0.x", image: mirror.acme/dotnet-sdk:9.0 }
project: { type: nx, name: web } # the Nx project, when it isn't the service's name
project: nx                     # the type alone: its default version, image and commands
project:                        # your own commands, in the type's image
  type: nx
  run: |
    npm ci --legacy-peer-deps
    npx nx build web --configuration=production
project: { image: golang:1.23, run: go generate ./... }  # no type: your image, your commands
```

| `type` | Runs | Default image |
|---|---|---|
| `dotnet` | `dotnet restore` | `mcr.microsoft.com/dotnet/sdk:<version>`, `9.0` |
| `nx` | `npm ci`, then `npx nx build <name>` | `node:<version>`, `22` |
| any other, or none | nothing: the Dockerfile builds it all | none: the runner |

- `run` replaces the type's commands. It is a shell script, one line or a `|` block, run as a test's `run` is: with `sh -e -c`, so it stops at the first command that fails, at the repository's root, with `WAAS_SERVICE` set.
- `version` is the toolchain's: .NET's, Node's for `nx`. `9.0.x` is the tag `9.0`.
- `image` replaces the default, such as a mirror; without a type, it is where `run` runs, else the runner.
- `name` is the project's name in its workspace, an Nx project's; default the service's name.
- A type gives no build arguments: say them in `build.args`.
- The repository is mounted at `/src`, the commands run as the runner's user, and `HOME` is a directory kept on the runner (`waas/home` in its cache directory), so package caches, such as NuGet's and npm's, outlive the run.
- A service's `project` merges over its repository's: `project: { version: "8.0.x" }` keeps the type.

## Tests

```yaml
tests:
  - { name: unit, run: dotnet test }
  - { name: lint, run: hadolint Dockerfile, image: hadolint/hadolint, continue_on_error: true }
  - { name: contract, run: dotnet test tests/Contract, phase: post_build, image: project }
  - { name: smoke, jig: test/jig.yaml, phase: post_build }
  - name: policy
    jig: policy/jig.yaml
    phase: post_build
    checkout: { repository: acme/platform, ref: main, token_env: PLATFORM_TOKEN }
```

| Field | Default | What it is |
|---|---|---|
| `name` | required | letters, digits, `_` and `-` |
| `run` or `jig` | one of them | a shell script, one line or a `|` block, run with `sh -e -c` as `project.run` is; or a [jig](https://github.com/intentd/jig) file run with `jig run <file> -s <image>` |
| `phase` | `pre_build` | `pre_build`, before anything is built; `post_build`, on the built image before it is pushed: an image whose tests fail is never published |
| `directory` | the root | where the test runs, from the repository's root |
| `image` | by phase | where a `run` test runs: an image, or `project` for the project's toolchain image. Without it, a `pre_build` test runs in the project's toolchain image and a `post_build` test on the runner, next to the built image. A jig test always runs on the runner |
| `continue_on_error` | `false` | report a failure without failing the delivery |
| `checkout` | the service's repository | another repository the test runs in: `repository` (owner/name on the CI's git host, or a git URL), `ref` (a branch or tag, default `main`) and `token_env`, the environment variable holding a token that reads it. It's cloned once before the first test runs, and the test's `run`, `jig` and `directory` are from its root |

- Every path, and every `image: project` on a project without a toolchain, is checked before the first test runs.
- A failed test fails the delivery, after the phase's other tests have run.
- A service's tests are laid over its repository's by `name`: one named like a repository test replaces it.
- Each test gets `WAAS_TEST`, `WAAS_PHASE`, `WAAS_SERVICE` and, after the build, `WAAS_IMAGE`: the built image, or an imported one as its Dockerfile names it (`name:tag`), pulled by its digest and tagged so.
- A checkout's token is read from `token_env` when the tests run, and must be set then; the file only names the variable.
- A promoted image is not tested again.

## Registry

Images are pushed to `waas.yaml`'s `registry` (`$ARTIFACT_REGISTRY`), unless a service should go elsewhere. That is the platform's to say, in its services file, set in layers as `values` is: the service's own, laid over its repository's, over its environment's, over `waas.yaml`'s.

```yaml
environments:
  - { name: staging, branch: dev, registry: europe-docker.pkg.dev/acme/staging }
  - { name: production, branch: main, registry: europe-docker.pkg.dev/acme/prod }
services:
  - { repository: shop, name: api }
  - { repository: shop, name: vault, import: true, registry: europe-docker.pkg.dev/acme/vendors }
```

- **Promotion** copies an image from the registry its source environment pushed it to, to the registry of the environment it promotes to.
- **`--set registry=…`** still wins over every layer, for one run.
- A plan needs a registry only for a service that has none of its own.

## Where the image is written

By default each environment's values are in `environment/<environment>/`, YAML files with a `services` map, and a service's tag is `services.<name>-<domain>.tag`, in exactly one file there. `values` says where else to write, and what; set it on an environment, a repository or an entry, each laid over the one before:

```yaml
values:
  path: environment/{environment}   # a values file, or a directory with exactly one file holding the service
  key: services.{name}-{domain}     # the service's dotted path in that file
  image:
    tag: tag                        # the fields written, relative to key
```

A layer that sets `image` replaces the one below it whole:

| `image` | Writes | For |
|---|---|---|
| `{tag: tag}` | `build-12-sha-0bf6e22` | the default: a chart that sets the repository itself |
| `{repository: image.repository, tag: image.tag}` | `europe-docker.pkg.dev/p/r/api-staging` and the tag | the common Helm shape |
| `{ref: image}` | `europe-docker.pkg.dev/p/r/api-staging:build-12-sha-0bf6e22` | plain manifests, kustomize, or a chart that takes the whole image |
| `digest: image.digest`, beside any of them | `sha256:…` | running exactly the image that was signed |

- `path` and `key` take `{environment}`, `{name}` and `{domain}`. Paths stay inside the GitOps repository; keys are dotted paths of letters, digits, `_` and `-`.
- A write changes only the bytes of the fields it writes: comments, quoting, key order and blank lines stay, so the commit's diff is those lines alone. A missing field is added as the first entry of its service.
- A value shared through a YAML anchor, or reached through an alias, is refused: writing it would change every service that shares it.
- The push rebases on whatever was pushed meanwhile, and retries; a rebase that conflicts stops, since another run wrote the same field.
- A re-run changes nothing when every field already holds this run's image.

## Writing through a pull request

Some writes should wait for a person even after every check passed: production, or Vault and Keycloak, whatever their environment. `pull_request` writes the image the same way, to the same field, but in a pull request (in GitLab, a merge request) into the GitOps branch instead of a push to it.

```yaml
environments:
  - { name: staging, branch: dev }
  - { name: production, branch: main, pull_request: {} }

services:
  - { name: api }                    # production: a pull request
  - { name: worker, pull_request: false }   # production: pushed
  - name: vault
    import: true
    pull_request:
      title: "{environment}: Vault {image_tag}"
      description: "Read the upgrade notes before merging."
```

It's set in layers, as `values` is: the environment's, the repository's, then the entry's, each field over the one before. `{}` takes the defaults, and `false` on a layer pushes again.

| Field | Default | What it is |
|---|---|---|
| `title` | `{environment}: Update {service} to {image_tag}`, the commit's message | the pull request's title |
| `description` | how the image came and what it is: ``Built and signed `<image>`.``, ``Promoted from staging and signed …``, ``Imported …`` | the text above the summary |

`title` and `description` take `{app}` (the values file's name, `backend` for `backend.yaml`), `{environment}`, `{service}` (the delivery name, `<name>-<domain>`) and `{image_tag}`.

- **One branch per service and environment:** the write goes to `waas/<environment>/<service>`, pushed over whatever it held, and the pull request is from it. A later delivery of another image before it's merged replaces the change and updates that pull request, its title and body included; once it's merged or closed, the next one opens a new one.
- **Unchanged while it waits:** when that branch holds this run's image, the one it would promote, or (with [`build.paths`](#building-what-changed)) one built from the paths as they are now, and its pull request is open, nothing is built, copied or proposed: the outcome is `unchanged`, and the pull request is linked. The online plan decides it too, so no delivery starts for it: its line shows the image waiting and the pull request (`= vault: … → … (unchanged, proposed: <url>)`). Reading pull requests, the plan's `$GIT_TOKEN` needs `pull-requests: read`.
- **The body is the delivery's summary:** the description (by default, the line saying the image was built, promoted or imported), then the same table as the run's summary (the image, the commit, how it was built, promoted or imported, the values file) and the policy's findings, the image scan's among them.
- **The forge is the GitOps repository's:** github.com, gitlab.com, or the server of the CI the delivery runs in (GitHub Enterprise or a GitLab instance). `gitops.repo` must name a repository there. `$GIT_TOKEN`, which pushes, opens it too, so it needs to be allowed to open pull requests (on GitHub, `pull-requests: write`).
- **Promotion waits for the merge:** a later environment promotes what the GitOps branch holds, so an image still in a pull request isn't promoted yet.
- **The result says proposed:** the outcome is `proposed`, and `pull-request` is the pull request's page ([outputs](outputs.md#waas-deliver)). The run's summary and the notice link it, and leave out the live deployment's link.
- **Not with `write: false`:** that writes nothing, so there's nothing to propose.

## Writing nothing

When something else writes the tag, such as a Terraform stack that pins the version, or a tool of your own that takes it from the delivery's result, `write: false` delivers the image without the GitOps repository. It's built, or imported, tested, scanned, pushed, signed and its SBOM attested, the same as any other; the delivery ends there.

```yaml
- { name: worker, write: false }                  # built from your code
- { name: kyverno, import: true, write: false }    # an image imported
```

`write: false` is the same on a built service and an [imported](#importing-an-image) one.

- **Unchanged means the registry holds it:** a delivery whose image is at `<registry>/<name>-<domain>:<tag>` already does nothing. An import's tag is its Dockerfile's, so it's delivered once per version; a build's is the run's, so every run builds.
- **It's never promoted:** no tag of it is written to promote from, so each environment builds or imports its own. It sets no `promote` of its own, and no other service's `promote.service` names it.
- **No credentials to plan:** when no service in the plan writes, `plan` reads neither the GitOps repository's values nor the registry, as `--offline` does: it needs no `GIT_TOKEN` to write and no `ARTIFACT_REGISTRY`. Every service delivers, and each delivery checks the registry itself. `deliver` still pushes the image, so it needs the registry.
- **No `values`:** there's nowhere to write.
- **No `build.paths`:** there's no image written to compare them with.
- **The result says what was pushed:** `image` is the whole reference with its digest, and `file` is empty ([outputs](outputs.md#waas-deliver)).

## Delivery dependencies

In a monorepo, a service can wait for others to be delivered before it is. `needs` lists them:

```yaml
services:
  - { repository: shop, name: api }
  - { repository: shop, name: storefront, needs: [api] }
```

`storefront` is written to GitOps only once GitOps holds `api`'s image tag for this run. Services are still built independently: `needs` orders delivery, not building. It orders writes to GitOps, not rollouts: the GitOps controller may reconcile both together, and nothing waits for `api` to be healthy.

To wait longer than the default 5 minutes, use the full form:

```yaml
needs: { dependencies: [api, worker], timeout: 15m }
```

| Field | Default | What it is |
|---|---|---|
| `dependencies` | none | the services, by name, in the same repository |
| `timeout` | `5m` | a positive Go duration: the longest to wait for all of them |

- **When the wait starts:** after the service's own image is built and published, so the timeout doesn't count its build. It does count whatever its dependencies still have to do.
- **Only changed services:** a dependency that is unchanged, or not in this environment's plan, isn't waited for.
- **This run's tag:** if a newer run writes over a dependency's tag before it is seen, the wait times out.
- **Failure:** when the timeout expires, this service's delivery fails, including when a dependency failed early. Other services carry on. Rerunning it checks again.

A services file is refused when a service with `needs`:

- is not in a monorepo, or has `write: false`;
- names itself, a service its repository doesn't have, or one with `write: false`;
- names a service that shares no environment with it, or one delivered by pull request in a shared environment.
- leads back to itself through the services it names (`api → web → api`).

## Importing an image

A service that isn't built from your code, such as Keycloak or a vendor's agent, is delivered from the image it's given, through the same pipeline as a built one: policy, scan, signing and the SBOM, the GitOps write, the record and the notice. `import: true` says so, and its Dockerfile names the image:

```dockerfile
# keycloak/Dockerfile
ARG VERSION=26.1.2
FROM quay.io/keycloak/keycloak:${VERSION}
```

```yaml
- { repository: platform-images, name: keycloak, import: true, build: { dockerfile: keycloak/Dockerfile } }
```

- **The Dockerfile is one `FROM`,** with only comments and `ARG`s before it, and no stage name. Anything more is a build, and the plan stops on it. That's a file Dependabot and Renovate keep current.
- **Its tag is what the GitOps repository is given.** A digest, when the `FROM` pins one (`:26.1.2@sha256:…`), is what's delivered; else the tag's digest is looked up once, and everything after uses it.
- **Delivering it:** its `post_build` tests run on the image, pulled by digest and tagged as the `FROM` names it, and the policy's `image_scan` scans it, both before anything is copied, so a failure copies nothing. Then it's copied to `<registry>/<name>-<domain>:<tag>`, signed with its SBOM attested, and written. The outcome is `imported`.
- **Promotion compares tags:** when the environment before already runs the same tag, its copy is promoted; else the image is imported again.
- **`import: { verify: … }`** checks the image's own signature first, with the verifiers signing uses: `verify: { key: <cosign key reference> }`, or `verify: { keyless: { identity: <regular expression>, issuer: <OIDC issuer> } }`. With plain `import: true`, waas takes the image as checked already, by whoever chose it.
- **Not with an import:** `project`, `build.target`, `build.context`, `build.secrets` and `build.paths`, and `pre_build` tests: nothing is built.

[`examples/images`](../../examples/images/) is a repository of imported images.

## Building what changed

A build's tag is the run's, so without `build.paths` every run builds every service the plan delivers: in a repository of several services, a change to one rebuilds, and rolls out, them all. `build.paths` names the files a service's image is built from, each a file or a directory, from the repository's root:

```yaml
repositories:
  shop:
    build: { paths: [Dockerfile, package.json, package-lock.json, nx.json, libs] }   # what every app is built from
services:
  - { repository: shop, name: booking, build: { paths: [apps/booking] } }
  - { repository: shop, name: admin, build: { paths: [apps/admin] } }
```

A service's paths add to its repository's: booking is built again when `apps/booking` changes, or any of the files every app shares; a change under `apps/admin` alone leaves it as it is.

A path is a file, a directory (everything under it) or a glob: `*`, `?` and `[…]` within a segment, `**` for any number of segments. `!` in front excludes: a file counts when it matches a path included and none excluded, wherever the exclusion is written. Changes that never reach the image, such as tests and docs, then roll nothing out:

```yaml
repositories:
  shop:
    build: { paths: [Dockerfile, package.json, package-lock.json, nx.json, libs, "!**/*.md"] }
services:
  - repository: shop
    name: booking
    build: { paths: [apps/booking, "!apps/booking/**/*.spec.ts", "!apps/booking/e2e"] }
```

Paths that only exclude, once laid over the repository's, include every other file: a repository whose every change but its docs builds says only that.

```yaml
repositories:
  shop: { build: { paths: ["!**/*.md"] } }
```

- **Unchanged while its paths are:** the delivery reads the image the values hold. When it's a waas build in this registry (`build-<run>-sha-<commit>`) and none of the paths differ between that commit and the one delivered, it's kept: the outcome is `unchanged`, and nothing is built or written. Else it builds, as it would without `build.paths`; a comparison that fails builds too.
- **Promotion compares them too:** the environment after promotes the image while none of its paths differ, rather than while no file of the whole repository does ([Promotion](#promotion)).
- **Only the paths count:** a change to the service's entry in this file, such as its `build.args`, rebuilds it only with a change to one of its paths. To rebuild an image whose files haven't changed, for the security fixes of its base image, change one of them: a date in a comment, or an `ARG` that changes the build.
- Commits are compared as `deliver.compare` says ([waas.yaml](waas-file.md)). GitHub's comparison lists at most 300 files: when that many differ and none of them is one of the paths, waas can't tell, and builds.
- **Not with an import,** which is delivered once per version of its tag, nor with `write: false`, which writes no image to compare with.

## Reusing a build

A delivery builds, tests, scans and pushes the image, then writes its tag to GitOps. When the push worked and the write didn't (the GitOps repository was busy, a token expired, signing failed), running the delivery again builds the same image from the start. `build.policy` asks the registry first:

```yaml
repositories:
  shop: { build: { policy: if_not_present } }          # nothing runs again
services:
  - { repository: shop, name: api }
  - { repository: shop, name: web, build: { policy: always } }   # this one rebuilds
  - repository: shop
    name: payments
    build:
      policy:
        if_not_present:
          scan: true     # its scan again
          tests: true    # and its post_build tests
```

| `policy` | What it does |
|---|---|
| `always` (default) | builds |
| `if_not_present` | takes the image at this run's tag (`build-<run>-sha-<commit>`) when the registry holds it, else builds |
| `{ if_not_present: { scan, tests } }` | the same, and on an image taken from the registry runs its image scan (`scan`) and its `post_build` tests (`tests`) again; both are `false` unless set |

The layers merge: `if_not_present` settings add up key by key, so a repository says `if_not_present` and a service adds `scan`. `always` replaces the whole policy, so a service that says it drops its repository's `scan` and `tests` too.

- **The image** is taken as it is: nothing is built. Its tests and scan ran before it was pushed, and an image that fails either is never pushed. Its digest is read from the registry, and the tag is written.
- **A rollback** is the same: rerun an old delivery and its image, still in the registry, is written to GitOps again, and the controller syncs it, with nothing in the cluster knowing it went back. The rules may have changed since, so `scan` and `tests` run today's again, and the policy's `blackout` and `delivery_windows` still apply.
- **With signing on,** an image whose signature verifies is left as it is, and one that doesn't is signed now, with its SBOM attested. Signing isn't a setting here: an image waas writes is signed when the platform says so. Without signing, the registry's tag is trusted.
- **A service that writes nothing** is already unchanged when the registry holds its image, and nothing runs again. An import is never built, so it has no build policy.
- **A new commit or run** has a new tag, so it builds.

## Promotion

When an environment delivers code the environment before it already built, `deliver` copies that image to the new name and writes its tag, instead of building again: when comparing the commit the earlier image was built from with the commit being delivered lists no changed files, of the service's `build.paths` when it has them ([Building what changed](#building-what-changed)), else of the whole repository. The image is read where that environment writes it. With signing on, only an image with a valid signature is promoted, and the copy is signed; an image without one is built again. A copy within one registry mounts the layers rather than pulling them. Images must take their settings at runtime for this to be safe.

`promote` says where from:

```yaml
promote: false                                      # never promote: always build
promote: { from: staging }                          # promote from staging, the same service
promote: { from: staging, service: api-v2 }         # from a service of another name there
promote: { from: staging, max_age: 72h }            # only promote images up to 72 hours old
promote: { from: staging, service: api-v2, max_age: 24h }
# unset: the environment before this one, the same service
```

`from` is an environment, not a domain: two environments can share a domain. It promotes the environments after it in `environments`' order; `from` itself, and those before it, build. `service` is for a source of another name, such as a renamed service. `max_age` limits the age of an image that may be promoted. It is a Go duration, such as `24h` or `72h`. The age is based on the creation time recorded in the OCI image config, not when the image was pushed to the registry. When an image exceeds the limit, or its creation time cannot be determined, waas builds it instead. An unset or zero `max_age` imposes no age limit.

A service with `write: false` is never promoted ([Writing nothing](#writing-nothing)). `waas.yaml`'s `deliver.promote: false` turns promotion off for every service.

## Signing

How images are signed is how waas runs, so it's the GitOps repository's `waas.yaml`, `deliver.signing`, not this file's ([Signing](waas-file.md#signing)). A repository has no `waas.yaml` to change it in.

## Policy

`policy` is the platform's rules for what may be delivered: rules a service can't override, checked before anything is built. It sits at the end of the file, beside `services`, and only a services file in the GitOps repository may hold it (`--services-from gitops`): a repository's own file with a `policy` is an error, since a team would otherwise be checked against rules it can edit.

```yaml
policy:
  on_violation: warn                 # every rule's, unless it sets its own: warn, deny or off
  base_images:
    on_violation: deny
    allow:
      - { image: mcr.microsoft.com/dotnet/aspnet, version: ">= 8.0, < 11" }
      - { image: nginx, version: "^1.27" }
      - { image: gcr.io/distroless/* }   # any image under it, any tag
    environments:
      staging: { on_violation: warn }  # an environment's own
    services:
      payments: { on_violation: deny } # a service's own, in every environment
  exceptions:
    - { repository: shop, service: legacy-api, environment: staging, rule: base_images, reason: "on .NET 6 until the migration", until: 2027-03-31 }
```

| Field | What it is |
|---|---|
| `on_violation` | What a violation does: `warn` reports it, `deny` stops the run, `off` disables the check. Default `warn` |
| `<rule>.on_violation` | The rule's own setting, overriding the policy default |
| `<rule>.environments.<name>.on_violation` | The rule's setting for one environment, overriding the rule's own setting |
| `<rule>.services.<name>.on_violation` | The rule's setting for one service (its name in the file), across every environment, overriding the environment's setting. Use this to require certain services to be clean while others only warn |
| `exceptions` | Services excused from a rule, identified by repository, service, environment and rule |
| `exceptions[].repository` | Required repository containing the service |
| `exceptions[].service` | Required service name as declared in that repository's services file |
| `exceptions[].environment` | Required environment where the exception applies |
| `exceptions[].rule` | Required rule the service is excused from |
| `exceptions[].reason` | Required explanation for the exception |
| `exceptions[].until` | Required expiry date (`YYYY-MM-DD`); the exception remains valid through that day |

Exceptions are matched by repository, service, environment and rule. A service with the same name in another repository, or in another environment, is not covered.

> [!IMPORTANT]
> Exceptions are deliberately narrow: each entry applies to exactly one repository, one service, one environment and one rule.

**`base_images`** is the images a service's Dockerfile may build from. `allow` lists the only ones it may, or `block` the ones it may not; set one, not both. Both name images the same way:

- **`image`:** a reference without a tag (`nginx` is `docker.io/library/nginx`), or a prefix ending in `/*`.
- **`version`:** a constraint on the tag's version, in [Masterminds semver](https://github.com/Masterminds/semver) syntax: `^1.27` (1.27 or later, under 2), `~1.27` (patches of 1.27), `>= 8.0, < 11`, `= 1.27.3`. Terraform's `~>` is refused, since Masterminds would read it differently. Without a version, any tag.

An imported service's `FROM` is checked the same way: the image it imports must be allowed. The tag's version is its leading digits: `8.0-alpine` is 8.0, `v1.27.3-bookworm` is 1.27.3. Every `FROM` of the stage built (`build.target`, else the last) and of the stages it reads (`FROM <stage>`, `COPY --from`, `RUN --mount=from=`) is checked, with the build arguments the delivery passes filled in over the `ARG` defaults. An earlier stage and `scratch` aren't images. A tag without a version, or a digest alone, can't meet a `version`.

**`block`** refuses the images it names, and permits the rest. Without a `version`, every tag is blocked. With one, the versions it matches are, and so is an image whose version can't be told (`latest`, or a digest alone), since it could be one of them. It names what it blocks and nothing else: the same image from a mirror needs its own entry.

```yaml
policy:
  base_images:
    on_violation: deny
    block:
      - { image: node, version: "< 22" }
      - { image: docker.io/untrusted/* }
```

**`by_digest: true`** requires every base image to be pinned by digest (`nginx:1.27@sha256:…`); the default is `false`. An `allow` entry's own `by_digest` wins for the images it names, the first that sets it. It goes with `allow`, with `block` or alone; alone, any image, pinned. A finding says what to write, looked up from the tag; if the lookup fails, it is still a violation. Once an image is pinned, Docker ignores its tag, so a `version` constraint checks only what the tag says.

```yaml
policy:
  base_images:
    on_violation: deny
    by_digest: true
    allow:
      - { image: mcr.microsoft.com/dotnet/aspnet, version: ">= 8.0, < 11" }
      - { image: gcr.io/distroless/*, by_digest: false }
```

**`image_scan`** scans the image a delivery builds for known vulnerabilities, with [Trivy](https://trivy.dev), after it's built and before it's pushed: a denial pushes nothing. An imported image is scanned before it's copied. The CI installs Trivy only when the policy has `image_scan` (the GitHub action and the GitLab template do); elsewhere `trivy` must be on `PATH`.

```yaml
policy:
  image_scan:
    on_violation: deny
    trivy: v0.77.0                     # the release to install; default the latest
    severity: [CRITICAL, HIGH]         # what counts; this is the default
    ignore_unfixed: true               # skip what has no fix yet; default false
    ignore_files:
      api: security/api.trivyignore    # in the GitOps repository, by service
```

| Field | What it is |
|---|---|
| `trivy` | the Trivy release, `vX.Y.Z`; without it, the latest |
| `severity` | the severities that count: `UNKNOWN`, `LOW`, `MEDIUM`, `HIGH`, `CRITICAL`. Default `[CRITICAL, HIGH]` |
| `ignore_unfixed` | skip vulnerabilities without a fixed version |
| `ignore_files.<service>` | a [`.trivyignore`](https://trivy.dev/latest/docs/configuration/filtering/) for the service, a path in the GitOps repository |

A service's ignore file lives in the GitOps repository, where the platform reviews it (a `CODEOWNERS` entry for its directory), never in the service's repository: Trivy is always given one, an empty file when the service has none, so a repository's own `.trivyignore` is never read. The finding counts the vulnerabilities by severity, and the run's summary lists them in a table, the most severe first: each with its package, the version installed, the version that fixes it, and a link to its advisory. `WAAS_TRIVY_CACHE` keeps Trivy's database between runs.

**`blackout`** prevents delivery on specified dates, such as public holidays, release freezes or maintenance periods. Dates are inclusive and use `YYYY-MM-DD`. `until` is optional; without it, the blackout applies to the `from` date only. `timezone` determines which calendar date is used when checking the blackout, defaulting to UTC.

```yaml
policy:
  blackout:
    dates:
      - from: "2026-12-24"
        until: "2027-01-04"
    timezone: Europe/London
    message: "Deliveries are suspended for the holiday release freeze."
    on_violation: deny
```

This prevents deliveries from December 24 through January 4, inclusive, using London calendar dates.

| Field | What it is |
|---|---|
| `dates` | Required, non-empty list of blackout date ranges |
| `dates[].from` | Required start date, `YYYY-MM-DD` |
| `dates[].until` | Optional end date, `YYYY-MM-DD`; inclusive. Without it, the blackout is for one day |
| `timezone` | IANA timezone used to determine the current calendar date; defaults to `UTC` |
| `message` | Optional explanation reported when delivery falls within a blackout |

Expired blackout dates produce a warning during validation; they do not make the configuration invalid.

**`delivery_windows`** limits when services may be delivered. It contains one or more windows. Each window's `schedule` is a five-field cron expression defining when it opens; `duration` says how long it stays open. `timezone` is the [IANA](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones) timezone used to evaluate that window's schedule, defaulting to UTC.

```yaml
policy:
  delivery_windows:
    on_violation: deny
    windows:
      - schedule: "0 17 * * 1-5"
        duration: 2h
        timezone: Europe/London
        message: "Weekday production window."
      - schedule: "0 9 * * 6"
        duration: 3h
        timezone: Europe/London
        message: "Saturday production window."
```

This allows deliveries from 17:00 to 19:00, Monday to Friday, or from 09:00 to 12:00 on Saturday, using London time. The windows are additive: delivery is permitted if **any** configured window is open. If windows overlap, delivery remains permitted; there is no precedence between them. Each window's start is inclusive and its end is exclusive.

| Field | What it is |
|---|---|
| `windows` | Required, non-empty list of delivery windows |
| `windows[].schedule` | Required, five-field cron expression for when that window opens |
| `windows[].duration` | Required, positive Go duration for how long that window stays open, such as `30m` or `2h` |
| `windows[].timezone` | IANA timezone for that window's schedule; defaults to `UTC` |
| `windows[].message` | Optional explanation reported when delivery is outside the allowed windows. Shown in step summary in GitHub and logs elsewhere |
| `windows[].dates` | Optional list of `{ from, until }`, as `blackout`'s: the window applies only when it opens on one of these days, in its timezone; `until` is optional and inclusive. Without it, the window applies every day its schedule says |

A window with `dates` is how to allow a one-off delivery, such as an emergency rollout, without changing the schedule for everyone else:

```yaml
policy:
  delivery_windows:
    on_violation: deny
    windows:
      - { schedule: "0 11 * * 1-5", duration: 2h, timezone: Europe/London }
      - schedule: "0 14 * * *"
        duration: 2h
        timezone: Europe/London
        message: "emergency rollouts for the api service"
        dates: [ { from: "2026-12-22" } ]
```

Expired `dates`, as blackout's, produce a warning during validation.

The windows are checked against the current time by `plan`, and again by `deliver` ([When it's checked](#policy)), so a plan made while a window was open doesn't deliver after all windows have closed.

**When it's checked:**

- **By `plan`:** `base_images`, `blackout` and `delivery_windows`, for every service that changes, before anything is built. Findings are reported where the CI shows them (GitHub: the summary's Policy section and annotations; elsewhere, the log) and carried on each service in the plan; `policy_warnings` counts the warnings. One denial stops the whole run, so a monorepo commit never delivers in part.
- **By `deliver`:** every delivery is made from a plan, and checks its service against the plan's policy again before it builds.
- **Before the write:** `blackout` and `delivery_windows` are checked once more, after any wait for `needs` and before GitOps is written or a pull request opened. If all windows have closed, or a blackout has begun, during the build or the wait, the write stops. The image may already be in the registry.
- **`image_scan`** runs only in `deliver`, which has the image. Its denial fails that service's delivery, and the others carry on.

Time rules (`blackout` and `delivery_windows`) are checked when waas writes. A pull request opened inside a delivery window can still be merged outside it.