# Changelog

Notable changes to waas. It is before 1.0, so a minor version may change fields and defaults: **Changed** lists each one that can break an existing setup.

## Unreleased (0.2.0)

### Added

- **`waas build`**, with `waas plan --build`: a delivery's `pre_build` tests, build, `post_build` tests and image scan, publishing nothing. For checking a pull request with the rules the platform already declared. `deliver` refuses a plan made for it ([`waas build`](docs/reference/cli.md#waas-build)).
- **`needs`**: in a monorepo, a service's GitOps write waits for the services it names to be written first, with an optional `timeout`. Builds stay parallel ([delivery dependencies](docs/reference/services-file.md#delivery-dependencies)).
- **`base_images.block`**, as an alternative to `allow`: refuse named images, or versions of them ([policy](docs/reference/services-file.md#policy)).
- **`base_images.by_digest`**: require base images to be pinned by digest. A finding says what to write.
- `-p` and `-s` for `--plan` and `--service`, on `waas build` and `waas deliver`.
- A release's notes are its section of this file.

### Changed

- **`services` has defaults.** `services.from` is `gitops` (was `repository`), `services.dir` is `services` (was the root) and `services.catalog` is `services` (was none). A repository whose services file is in the repository itself now needs `services.from: repository`.
- **`plan` is offline when no service writes to GitOps**, as `--offline` is, so it needs neither `GIT_TOKEN` nor `ARTIFACT_REGISTRY`. Every service delivers, and each delivery checks the registry itself.
- A `delivery_window` or `blackout` is checked again just before a service is written to GitOps, so a build that ran past the end of a window doesn't write.

### Fixed

- `needs` failed for any changed dependency when `deliver` read its plan from a file.

## 0.1.0

The first release: delivery from CI that records the result in Git, with no server to run.

- `waas plan`, `deliver` and `notify`; `validate` for the files; the GitHub workflow, the GitLab template and a plain CLI.
- A services file for what each repository delivers, with environments, branches and `deliver_on`; `waas.yaml` for how waas runs.
- Building with project types (`dotnet`, `nx`), tests (`pre_build` and `post_build`, shell or [jig](https://github.com/intentd/jig)) and `build.paths` to build only what changed.
- Promoting an image from the environment before it, with `max_age`, and importing an image a Dockerfile names (`image: true`), with `verify`.
- Pushing and signing images (keyless or by key) and attesting their SBOMs.
- Writing a tag to GitOps by changing only its bytes, through a push or a pull request; `write: false` to publish only.
- Policy: `base_images` (`allow`), `image_scan` with Trivy, `signing`, `blackout` and `delivery_window`, each warning or denying, with expiring exceptions.
- Slack notices, and `extra` fields for a team's own data.

[Unreleased]: https://github.com/intentd/waas/compare/v0.1.0...HEAD
