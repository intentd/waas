# Changelog

Notable changes to waas. It is before 1.0, so a minor version may change fields and defaults. **Changed** lists each one that can break an existing setup.

## Unreleased

## 0.1.0

The first public release: delivery from CI that records the result in Git, with no server to run.

- `waas plan`, `deliver` and `notify`; `validate` for the files; the GitHub workflow, the GitLab template and a plain CLI.
- A services file for what each repository delivers, with environments, branches and `deliver_on`; `waas.yaml` for how waas runs.
- Building with project types (`dotnet`, `nx`), tests (`pre_build` and `post_build`, shell or [jig](https://github.com/intentd/jig)) and `build.paths` to build only what changed.
- Promoting an image from the environment before it, with `max_age`, and importing an image a Dockerfile names (`image: true`), with `verify`.
- Pushing and signing images (keyless or by key) and attesting their SBOMs.
- Writing a tag to GitOps by changing only its bytes, through a push or a pull request; `write: false` to publish only.
- Policy: `base_images` (`allow`), `image_scan` with Trivy, `signing`, `blackout` and `delivery_window`, each warning or denying, with expiring exceptions.
- Slack notices, and `extra` fields for a team's own data.