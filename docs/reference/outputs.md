# Outputs

What each command writes for the CI that calls it: step outputs, the result file and the GitLab child pipeline. In GitHub Actions the outputs are the step's; in GitLab they go to the dotenv file `WAAS_OUTPUT` names, as `WAAS_<NAME>` (`deliver` is `WAAS_DELIVER`, `image-tag` `WAAS_IMAGE_TAG`). Each command also writes a summary: the run's in GitHub Actions, stderr elsewhere.

## `waas plan`

The plan is printed as JSON on stdout: its environment, and each service with what it will do (`action`: `build`, `import`, `promote` or `unchanged`). [`deliver --plan --service`](cli.md#waas-deliver) reads it.

| Output | What it is |
|---|---|
| `deliver` | `true` when the push delivers and something changes |
| `changes` | how many services change |
| `matrix` | the services that change, as a JSON list: a job matrix. Each holds its name and what the plan adds (`delivery_name`, `gitops`, `promotion`, `action`, …), never what the services file declares, such as a test's script: a delivery reads that from the plan |
| `environment` | where the push delivers; empty when nowhere |
| `trigger` | why it delivers or doesn't: the environment's `deliver_on`, and whether this push meets it |
| `domain` | the environment's domain |
| `promote_from_environment`, `promote_from_domain` | the environment before, which services promote from unless their `promote` says otherwise; empty when none |
| `monorepo`, `service` | whether the repository delivers several services; the polyrepo's service |
| `all-services`, `<environment>-services` | every service the file gives the repository, as a JSON list; those of one environment |
| `signing_key`, `signing_keyless`, `signing_identity`, `signing_issuer` | how images are signed; all empty when they aren't |
| `policy_warnings` | how many of the policy's findings warn ([Policy](services-file.md#policy)); a denial fails the plan instead |

## `waas deliver`

| Output | What it is |
|---|---|
| `outcome` | `unchanged`, `promoted`, `built`, `imported`, or `proposed` (written through a pull request); empty when it failed before deciding |
| `status` | `success` or `failure` |
| `duration` | how long it took, in seconds |
| `no-changes`, `promoted` | `true` when the outcome is `unchanged`, `promoted` |
| `image-tag` | the tag delivered |
| `image` | the image as the values file holds it: the tag, the reference, or both, as the service's `values.image` writes them; for a service with `write: false`, the whole reference and its digest |
| `file` | the values file written, in the GitOps repository; empty for a service with `write: false` |
| `pull-request` | the page of the pull request the write was proposed in, for a service with `pull_request`, or that proposes it already when the outcome is `unchanged`; empty when it was pushed |

### The result file

`--result FILE` writes how the delivery ended as JSON, when it fails too. `notify --results` reads a directory of them; anything else may as well.

```json
{"service": "api-staging", "environment": "staging", "outcome": "built", "status": "success",
 "image": "build-12-sha-0bf6e22", "tag": "build-12-sha-0bf6e22", "duration": 95}
```

| Field | What it is |
|---|---|
| `service` | what the service delivered as: its values key and image name |
| `environment` | the environment |
| `outcome`, `status` | as the outputs |
| `image`, `tag` | the tag delivered |
| `duration` | how long it took, in seconds |
| `policy_warnings` | how many of the policy's findings for the service warn; `notify` adds them up and says so in the notice |

## `waas notify`

| Output | What it is |
|---|---|
| `notification_sent` | `true` when a notice was posted |

## The GitLab child pipeline

With `waas.yaml`'s `gitlab.pipeline` set, `plan` writes a pipeline delivering the plan to that file, for a `trigger` job to run:

```yaml
include:
  - remote: "https://raw.githubusercontent.com/intentd/waas/v0/templates/gitlab/deliver.yml"
stages: [deliver, notify]
"deliver api":
  extends: .waas-deliver
  variables:
    WAAS_PLAN_SERVICE: "api"
notify:
  extends: .waas-notify
  needs:
    - job: "deliver api"
      artifacts: true
  variables:
    WAAS_EXPECT: "api-staging"
```

- A job `deliver <name>` per service that changes, extending `.waas-deliver` with `WAAS_PLAN_SERVICE` set to the service's name in the plan; then one `notify`, extending `.waas-notify`, after them all with their artifacts (the result files), and `WAAS_EXPECT` set to what each delivers as, for `notify --expect`.
- With nothing to deliver, one job says so and the pipeline passes.
- `gitlab.include` names what is included, a list: each a URL, or an include entry as JSON (`{"project": "acme/ci", "file": "delivery.yml"}`). The files must define `.waas-deliver` and `.waas-notify`. [`templates/gitlab/deliver.yml`](../../templates/gitlab/deliver.yml) is waas's; a copy of your own may deliver differently, as long as it runs `waas deliver --plan plan.json --service "$WAAS_PLAN_SERVICE"`.
