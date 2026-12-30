# The environment

What `waas` reads from its environment, and how each caller sets it: the [GitHub workflow's inputs](#github-workflow-inputs) and the [GitLab template's variables](#gitlab-variables).

## Secrets

| Name | Needed by | What it is |
|---|---|---|
| `GIT_TOKEN` | `plan`, `deliver` | reads and pushes the GitOps repository; sent in a header, never the URL |
| `ARTIFACT_REGISTRY` | `plan`, `deliver` | where images go, `registry/path`: a service's image is `<it>/<name>-<domain>` |
| `WAAS_API_KEY` | `deliver`, when set | the key of the endpoint deliveries are recorded to ([Recording deliveries](#recording-deliveries)); without it, the CI's OIDC token |
| `SLACK_WEBHOOK_URL` | `notify` | the Slack incoming webhook; without it nothing is posted |

`waas` reads them from its environment, and nowhere else: wherever you keep them, your CI puts them there. GitHub Actions passes repository or organization secrets (`secrets: inherit`), or reads a store with its action (`hashicorp/vault-action`, `google-github-actions/get-secretmanager-secrets`, and the like), which also masks them. GitLab has CI/CD variables, masked, and its own secrets integration. `waas` never logs a value.

Signing in to the registry is the caller's, before `waas` runs: `waas` uses Docker's config and its credential helpers, nothing else.

## The run

`waas` reads the run from the CI it runs in. `--ci github|gitlab|plain` overrides the detection; `--set repository.name=…` and `--branch` override the CI.

- **GitHub Actions**, detected from `GITHUB_ACTIONS`: the run from `GITHUB_*`. Each command sets the step's outputs and summary.
- **GitLab CI/CD**, detected from `GITLAB_CI`: the run from `CI_PROJECT_NAME`, `CI_PROJECT_PATH`, `CI_COMMIT_REF_NAME`, `CI_COMMIT_SHA` and `CI_PIPELINE_IID`. Outputs go to the dotenv file `WAAS_OUTPUT` names, as `WAAS_<NAME>`. The job's OIDC token is `WAAS_ID_TOKEN`, an `id_tokens` entry. The summary goes to stderr.
- **Plain**, anywhere else: `WAAS_REPOSITORY`, `WAAS_BRANCH`, `WAAS_COMMIT` and `WAAS_RUN`, and for the notice and the record `WAAS_ACTOR`, `WAAS_COMMIT_MESSAGE`, `WAAS_RUN_ID` and `WAAS_RUN_URL`; what is unset comes from git. The OIDC token is `WAAS_ID_TOKEN`.

| Name | What it is |
|---|---|
| `WAAS_GITHUB_TOKEN` | GitHub's API: whether a push merged a pull request, and comparing commits for promotion and `build.paths` |
| `WAAS_GITLAB_TOKEN` | GitLab's API: whether a push merged a merge request |
| `WAAS_MERGED` | `true` or `false`: whether the push is a merged request's, instead of asking |
| `SIGSTORE_ID_TOKEN` | keyless signing's identity outside GitHub Actions |
| `COSIGN_PASSWORD` | the password of `deliver.signing.key` when it is a key file |
| `WAAS_TRIVY_CACHE` | Trivy's cache directory, for the policy's `image_scan` and the SBOM: its vulnerability database, kept between runs |

The image tag is `build-<run>-sha-<commit>`; without a run number, give `--tag`.

## Recording deliveries

Each delivery that changed something or failed POSTs a record of itself as JSON to the `url` of `waas.yaml`'s `dashboards.deliveries` ([Dashboards](waas-file.md#dashboards)), as it is: any system that keeps deliveries. Without it, nothing is sent.

It signs in as `Authorization: Bearer`: `WAAS_API_KEY` when set, else `WAAS_API_ID_TOKEN`, else the CI's OIDC token for the audience `waas`, whatever the CI. A record that fails is logged and never fails the delivery.

```json
{
  "environment": "staging",
  "service": "api-shop-staging",
  "status": "success",
  "outcome": "built",
  "duration_seconds": 95,
  "timestamp": "2026-12-08T09:30:00.000001",
  "commit_hash": "0bf6e22",
  "commit_author": "dev",
  "commit_message": "Fix the basket total",
  "run_url": "https://github.com/acme/shop-api/actions/runs/77",
  "image_tag": "build-12-sha-0bf6e22",
  "run_id": "77",
  "triggered_by": "dev",
  "vulnerabilities": [
    {
      "rule": "image_scan",
      "on_violation": "warn",
      "message": "api: reg.example/shop/api-shop-staging:build-12-sha-0bf6e22 has 1 known vulnerability (1 CRITICAL)",
      "vulnerabilities": [
        {
          "id": "CVE-2026-12345",
          "package": "example-library",
          "installed": "1.2.0",
          "fixed": "1.2.5",
          "severity": "CRITICAL",
          "url": "https://example.com/advisory"
        }
      ]
    }
  ]
}
```

`status` is `success` or `failure`; `outcome` is `built`, `imported`, `promoted` or `unchanged`, left out when it failed before deciding. `timestamp` is UTC with no zone.

`vulnerabilities` holds the findings of the policy's [`image_scan`](services-file.md#policy), whether it warned or denied: every vulnerability of the severities the policy names, the most severe first. `fixed` and `url` are left out when there is none. The whole field is left out when the scan found nothing or no image was scanned, as for a promotion, so its absence doesn't mean the image has no known vulnerabilities.

The recorded delivery's link goes in the run's summary and its notice: `service_link` filled from the record, else the `url` the endpoint answers with (`{"url": "https://…"}`).

## GitHub workflow inputs

The inputs of [`.github/workflows/delivery.yml`](../../.github/workflows/delivery.yml). Its secrets come with `secrets: inherit`: those above, and `REGISTRY_PASSWORD`. What waas does is [`waas.yaml`](waas-file.md)'s: the repository's and the GitOps repository's. `set` gives a setting over the files, for a workflow many repositories share.

| Input | Default | What it is |
|---|---|---|
| `file` | none | waas's settings: a `waas.yaml`, or a directory holding one; a repository has none |
| `set` | none | settings over `waas.yaml`'s, one `path=value` a line, as `--set` takes them: `gitops.repo=acme/gitops` |
| `registry` | none | the registry host docker signs in to, as `registry_username` (the actor) with `REGISTRY_PASSWORD`, else the job's token |
| `offline` | `false` | plan from the services file alone, every service delivering |
| `dry-run` | `false` | plan, and deliver nothing |
| `jig_version` | latest | the jig release for `jig` tests |

The workflow runs `plan`, a `deliver` job per service that changes (each in the GitHub environment the plan names), then `notify`. Its jobs use the actions in [`templates/github`](../../templates/github): `plan`, `deliver` and `notify`, each a call of the CLI, for a copy of the workflow of your own. `setup-waas` installs the CLI that goes with its ref: a release's own at `@v1.2.3`, the latest at `@v1`, built from its checkout at a branch.

## Settings

waas's settings are the GitOps repository's `waas.yaml`, and, for what is needed to find it, `--set`. A CI with no inputs of its own gives them in the environment:

| Variable | What it is |
|---|---|
| `WAAS_SET` | settings over `waas.yaml`'s, one `path=value` a line, as `--set` takes them, under the flags': `gitops.repo=acme/gitops`. GitLab's and plain shell's `set` |
| `WAAS_FILE` | a settings file, or a directory holding one, when `-f` isn't given |

## GitLab variables

The variables of [`templates/gitlab/delivery.yml`](../../templates/gitlab/delivery.yml) and [`templates/gitlab/deliver.yml`](../../templates/gitlab/deliver.yml). They are how the jobs run, with `WAAS_SET` saying where the GitOps repository is; what waas does is [`waas.yaml`](waas-file.md)'s, at the project's root (`gitops.repo`, `services.from`) and the GitOps repository's. Set them under `variables:` in `.gitlab-ci.yml`, or as the project's CI/CD variables; the secrets above are CI/CD variables, masked. On GitLab, the GitOps host is `$CI_SERVER_HOST` and its user `oauth2`, unless `waas.yaml` says otherwise.

| Variable | Default | What it is |
|---|---|---|
| `WAAS_GITLAB_INCLUDE` | the template's `templates/gitlab/deliver.yml` | the file the child pipeline includes, defining `.waas-deliver` and `.waas-notify`, unless `waas.yaml`'s `gitlab.include` names others |
| `WAAS_REGISTRY_LOGIN` | none | shell run before the plan and each delivery: the registry sign-in. Set it with `expand: false`, so each job expands it itself; the deliveries' copy is otherwise expanded in the trigger job, which has no `CI_JOB_TOKEN` ([`examples/gitlab`](../../examples/gitlab/.gitlab-ci.yml)) |
| `WAAS_ID_TOKEN_AUDIENCE` | `$CI_SERVER_URL` | the audience of `WAAS_ID_TOKEN`, the job's OIDC token |
| `WAAS_DELIVER_IMAGE` | `docker:cli` | the delivery jobs' image; projects build in their toolchain's image on the `docker:dind` service |
| `WAAS_IMAGE` | `docker:cli` | the plan and notify jobs' image: `sh`, or `apk` to add curl, git, jq and cosign |
| `WAAS_VERSION` | `latest` | the waas release |
| `WAAS_SOURCE` | `https://raw.githubusercontent.com/intentd/waas/v0` | where `install.sh` and `templates/gitlab/deliver.yml` are read: a fork, or a pinned ref |
