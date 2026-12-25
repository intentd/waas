# Changelog

Notable changes to waas. It is before 1.0, so a minor version may change fields and defaults: **Changed** lists each one that can break an existing setup.

## Unreleased

### Added

- **`build.policy`**: `if_not_present` takes the image this run already pushed, rather than building it again, for a delivery rerun after the push worked and the GitOps write didn't, or an old one rerun as a rollback. The object form `{ when, scan, tests }` runs the image scan and the `post_build` tests again on the image taken, which need `when: if_not_present`. Layered like the rest of `build`; `always` is the default ([reusing a build](docs/reference/services-file.md#reusing-a-build)).
- Two services of different repositories that would push the same image or write the same field are refused, as a service listed twice for a repository is: one would overwrite the other.

## 0.2.0

### Added

- **`include` for `environments`, `repositories`, `services` and `policy`**: each can be kept in one file or a list of files, from the directory of the file that includes it, instead of inline. Lists join in order and maps merge, a key in two files is refused, and a section is one or the other ([include](docs/reference/services-file.md#include)).
- A service listed twice for a repository is refused, whichever files say it.
- **A repository's block.** A service repository describes how its own services are built and tested in a `services.yaml` of its own, with only a `services` block (`project`, `build`, `tests`, `needs`, …). The platform's catalog registers which services it may deliver and says where each goes; a repository setting what is the platform's, or a service the platform hasn't registered, is refused ([a repository's block](docs/reference/services-file.md#a-repositorys-block)). `services.local` names another file.
- **`defaults` in a repository's block**: what every service of a monorepo has in common (`project`, `build`, `tests`), with `build.paths` adding up from the defaults to each service's own.
- **`waas plan` from the GitOps repository plans the whole catalog** when no repository is named, so a platform can plan locally with no `services.file`.
- **`waas validate`** checks a repository's own block, with nothing from the platform's file.
- **`registry` per environment, repository or service** in the services file, over `waas.yaml`'s: a service that goes to another registry says so where the platform reviews it. Promotion copies between them ([registry](docs/reference/services-file.md#registry)).
- **`waas build`**, with `waas plan --build`: a delivery's `pre_build` tests, build, `post_build` tests and image scan, publishing nothing. For checking a pull request with the rules the platform already declared. `deliver` refuses a plan made for it ([`waas build`](docs/reference/cli.md#waas-build)).
- **`needs`**: in a monorepo, a service's GitOps write waits for the services it names to be written first, with an optional `timeout`. Builds stay parallel ([delivery dependencies](docs/reference/services-file.md#delivery-dependencies)).
- **`base_images.block`**, as an alternative to `allow`: refuse named images, or versions of them ([policy](docs/reference/services-file.md#policy)).
- **`base_images.by_digest`**: require base images to be pinned by digest. A finding says what to write.
- **`delivery_windows`** takes several windows, and each can limit itself to `dates`, as `blackout`'s: a one-off window for an emergency rollout.
- `$WAAS_SET` and `$WAAS_FILE`, for a CI with no inputs of its own to say where the GitOps repository is.
- `-p` and `-s` for `--plan` and `--service`, on `waas build` and `waas deliver`.
- **Vulnerabilities in delivery records**: a record sent to `dashboards.deliveries` carries the image scan's findings in `vulnerabilities`, when there are any ([Recording deliveries](docs/reference/environment.md#recording-deliveries)).
- A release's notes are its section of this file.

### Changed

- **Breaking: a repository's `waas.yaml` isn't read.** How waas runs is the platform's, in the GitOps repository's `waas.yaml`; a repository has only its services block. What a repository's file said goes in `--set` or `$WAAS_SET` (`gitops.repo`, `repository.*`, `notify.*`), or `-f`. waas.yaml's own working directory is no longer looked in.
- **Breaking: `metadata` is gone.** `environments` is a top-level key of the services file. `default_environments` is `default: false` on the environments a service delivers to only when it names them, the file-wide `deliver_on` is each environment's own (default `merged`), and `description`, `notes`, `maintainer`, `requires` and `extra` on the file are `name` and `description`.
- **Breaking: `image: true` is `import: true`,** and `verify` goes inside it: `import: { verify: { key: … } }`.
- **Breaking: `delivery_window` is `delivery_windows`,** with its windows under `windows`: `{ schedule, duration, timezone, message }` each.
- **Breaking: `services` has defaults.** `services.from` is `gitops` (was `repository`), `services.dir` is `services` (was the root) and `services.catalog` is `services` (was none). `services.file` is the repository's name, as before.
- **Breaking: policy exceptions are scoped to one repository, service, environment and rule.** Each `exceptions` entry needs `repository`, `service`, `environment`, `rule`, `reason` and `until`, and excuses exactly that: a service of the same name in another repository or environment isn't covered. A duplicate entry is refused ([policy](docs/reference/services-file.md#policy)).
- **`plan` is offline when no service writes to GitOps**, as `--offline` is, so it needs neither `GIT_TOKEN` nor `ARTIFACT_REGISTRY`. Every service delivers, and each delivery checks the registry itself.
- `delivery_windows` and `blackout` are checked again just before a service is written to GitOps, so a build that ran past the end of a window doesn't write.

- `waas validate` reads the working directory's `waas.yaml` (and `services/services`), as it is about the files there; `plan` and `deliver` don't.

### Removed

- **Breaking: the policy's `signing` rule.** Signing is the platform's `waas.yaml`, and a repository has no file to change it in.

## 0.1.0

The first release: delivery from CI that records the result in Git, with no server to run.

- `waas plan`, `deliver` and `notify`; `validate` for the files; the GitHub workflow, the GitLab template and a plain CLI.
- A services file for what each repository delivers, with environments, branches and `deliver_on`; `waas.yaml` for how waas runs.
- Building with project types (`dotnet`, `nx`), tests (`pre_build` and `post_build`, shell or [jig](https://github.com/intentd/jig)) and `build.paths` to build only what changed.
- Promoting an image from the environment before it, with `max_age`, and importing an image a Dockerfile names (`image: true`), with `verify`.
- Pushing and signing images (keyless or by key) and attesting their SBOMs.
- Writing a tag to GitOps by changing only its bytes, through a push or a pull request; `write: false` to publish only.
- Policy: `base_images` (`allow`), `image_scan` with Trivy, `signing`, `blackout` and `delivery_window`, each warning or denying, with expiring exceptions. (`signing` and `delivery_window` are gone from 0.2.0.)
- Slack notices, and `extra` fields for a team's own data.

[Unreleased]: https://github.com/intentd/waas/compare/v0.1.0...HEAD
