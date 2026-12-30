# The CLI

`waas` is one program: `validate` checks the files, `plan` decides, `deliver` carries out one service's decision, `build` checks it without publishing, and `notify` reports the run.

Flags are for the run: which branch, which plan, where results go. Settings, such as where the GitOps repository is, the registry and signing, are fields of [`waas.yaml`](waas-file.md). Any of them can be given on the command line too, with `--set`.

## Settings: `-f` and `--set`

Every command takes these two flags.

| Flag | Default | What it is |
|---|---|---|
| `-f` | `$WAAS_FILE`, else none | waas's settings: a `waas.yaml`, or a directory holding one. A repository's working directory isn't read |
| `--set path=value` | `$WAAS_SET`, one a line | a field of `waas.yaml` by its dotted path, over the file's; repeat for more, the last winning, and over `$WAAS_SET` |

The value is YAML, so `true`, `3` and `[a, b]` are a boolean, a number and a list. Text that isn't valid YAML, such as `@here`, is taken as it is.

```console
waas plan --set gitops.repo=acme/gitops --set services.from=gitops --set registry=ghcr.io/acme
waas plan --set deliver.signing.key=gcpkms://projects/p/locations/l/keyRings/r/cryptoKeys/k
waas notify --results results --set notify.mention=@here
```

A path is checked as the file is, so `--set deliver.sign.key=…` is refused as an unknown field. What `--set` gives wins over a file given with `-f`, then the GitOps repository's `waas.yaml`, then the default.

## `waas validate`

```console
waas validate [services file]
```

Checks the files in the working directory: `waas.yaml` (`-f`, else the one here, when there is one), what `--set` gives, and a services file: the one given, else the one `waas.yaml` names, else the platform's catalog, `services/services`, else the repository's own `services.yaml`, checked as the block it is: it says only how services are made, with nothing that is the platform's. It lists everything wrong with them at once. `plan` and `deliver` check what they read too.

## `waas plan`

```console
waas plan [-o plan.json]
```

| Flag | Default | What it is |
|---|---|---|
| `-o`, `--output` | `waas.yaml`'s `plan`, else stdout | write the plan to this file, for `deliver --plan` |
| `--branch` | the CI's | the branch pushed |
| `--merged` | `$WAAS_MERGED`, else the CI's | whether the push merged a pull or merge request |
| `--offline` | | plan from the services file alone: no GitOps repository, registry or credentials; every service delivers |
| `--gitops-dir` | | a checkout of the GitOps repository, instead of cloning `gitops.repo` |
| `--tag`, `--commit` | the CI's | the run's image tag and commit |
| `--by-name` | | skip the files: deliver `repository.service` by its name alone |
| `--insecure` | | allow plain HTTP, for a local registry |
| `--build` | | plan for [`waas build`](#waas-build), as on a pull request: `--branch` is its target. Implies `--offline`, so every service of the environment is listed; `deliver_on`, `blackout` and `windows` don't apply, and `deliver` refuses the plan |

It prints the plan as JSON, or writes it to `--output`, and, in a CI, sets outputs such as `deliver`, `environment` and `matrix` (the services that change) and writes the summary. With `gitlab.pipeline` set in `waas.yaml`, it also writes a GitLab child pipeline for the plan. [Outputs](outputs.md) lists every output.

## `waas deliver`

```console
waas deliver --plan plan.json --service NAME [--result FILE]
```

| Flag | Default | What it is |
|---|---|---|
| `-p`, `--plan` | `waas.yaml`'s `plan` | the plan file: everything about the service comes from there |
| `-s`, `--service` | | the service's name in the plan |
| `--result` | | write how the delivery ended to this file, for `notify` |
| `--gitops-dir` | | a checkout of the GitOps repository, instead of cloning `gitops.repo` |
| `--insecure` | | allow plain HTTP, for a local registry |

Run in the GitOps repository itself with no repository named (`--set repository.name`), `plan` covers every service of its catalog, so a platform can plan locally with no `services.file`; `--gitops-dir` pointing at the working directory does the same, and naming a repository narrows it to that repository's.

When no service in the plan writes to GitOps (`write: false`, or `--build`), `plan` is offline without being asked: no `GIT_TOKEN` to write, no `ARTIFACT_REGISTRY`. A services file in the GitOps repository still needs read access, or `--gitops-dir`.

`deliver` always runs from a plan. To deliver one service by hand, plan first: `waas plan --offline -o plan.json && waas deliver --plan plan.json --service api`.

It outputs `outcome` (`unchanged`, `promoted`, `built` or `imported`) and `status`, among [others](outputs.md#waas-deliver). `waas.yaml`'s `dashboards` say where a delivery can be seen, and its summary links them: the GitOps controller's view of the app, and where deliveries are recorded ([Dashboards](waas-file.md#dashboards)). A record that fails never fails the delivery.

## `waas build`

```console
waas build --plan plan.json --service NAME
```

| Flag | Default | What it is |
|---|---|---|
| `-p`, `--plan` | `waas.yaml`'s `plan` | the plan file: everything about the service comes from there |
| `-s`, `--service` | | the service's name in the plan |

`build` runs one service's `pre_build` tests, build, `post_build` tests and image scan, as `deliver` would, and publishes nothing: no push, signature or GitOps write. An imported image is verified, tested and scanned where it is. No registry setting is needed to name the image.

On a pull request, plan against its target branch:

```console
waas plan --build --branch main -o plan.json
waas build --plan plan.json --service api
```

A pull request's build runs its code, so give that job no registry write, signing or GitOps write credentials.

## `waas notify`

```console
waas notify --results DIR [--expect SERVICES]
```

Reads every result in `DIR` and posts one notice to `$SLACK_WEBHOOK_URL`, only when something changed or failed, unless `waas.yaml`'s `notify.always` is `true`. Without a webhook it posts nothing. `notify.mention` says who the notice calls.

| Flag | Default | What it is |
|---|---|---|
| `--results` | | the directory of `deliver --result` files: one notice for the whole run |
| `--status` | | the delivery jobs' own result: `failure` fails the run whatever the results say |
| `--expect` | | the services that deliver: one without a result failed, for a CI that can't say a job failed |
| `--kind`, `--title` | | the notice's title; without `--results`, `--status`, `--service` and `--environment` say what it is about |
