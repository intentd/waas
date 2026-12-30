# waas.yaml

`waas.yaml` is waas's own configuration, the platform's: it lives in the GitOps repository, once, for every repository delivering through it. A service repository has none, and every field has a default, so waas can run with none: where the GitOps repository and the services file are, where images go, and how deliveries and notices run. [The services file](services-file.md) says what your repositories deliver and how they're built. `waas.yaml` says how waas runs.

```yaml
gitops:
  repo: acme/gitops
registry: europe-docker.pkg.dev/acme/images
dashboards:
  gitops: { name: Argo CD, url: "https://argocd.acme.dev/applications/argocd/{app}-{environment}" }
  deliveries: { name: Grafana, url: https://metrics.acme.dev/deliveries }
```

It is YAML or JSON (`waas.yaml`, `waas.yml` or `waas.json`; more than one of them in a directory is an error), and it is read strictly: a field this page doesn't list is refused, with the line it's on.

## Where it is read

`plan`, `deliver` and `notify` read what they need from it. Any field can be given on the command line too, with `--set path=value` ([the CLI](cli.md#settings--f-and---set)). In order, the first that says wins:

1. **`--set`**, the last given winning.
2. **`$WAAS_SET`,** one `path=value` a line, for a CI with no inputs of its own.
3. **A `waas.yaml` given with `-f` or `$WAAS_FILE`:** a file, or a directory holding one, for a run of your own. A repository's working directory isn't read. Paths in it are from its own directory.
4. **The GitOps repository's `waas.yaml`,** at its root: the platform's settings, once, for every repository delivering through it. `plan` reads it when it checks the GitOps repository out, and the plan carries it to `deliver --plan`.
5. **The default:** the environment (`$ARTIFACT_REGISTRY` for `registry`), else the table's.

Objects merge field by field: `--set deliver.signing.sbom=false` changes that one field, and the rest of `deliver.signing` comes from the files.

The GitOps repository's file can't set what is needed to read it, or what is read without it: `repository`, `plan`, `gitops.repo`, `gitops.host`, `gitops.ref` and `gitops.user`, `services.from`, and `notify`. Set them with `--set` or `$WAAS_SET`; the workflows' `set` input passes them.

## Fields

| Field | Default | What it is |
|---|---|---|
| `repository.name` | the CI's | the repository delivering, as the catalog names it |
| `repository.monorepo` | `true` | `false`: the repository delivers one service, `repository.service` |
| `repository.service` | the repository's name | the service a polyrepo delivers as |
| `plan` | stdout | the plan's file: `plan` writes it, `deliver` reads it |
| `gitlab.pipeline` | | in GitLab CI/CD, the child pipeline `plan` writes |
| `gitlab.include` | `$WAAS_GITLAB_INCLUDE` | the files it includes, defining `.waas-deliver` and `.waas-notify`: URLs, or GitLab include entries as JSON |
| `gitops.repo` | | the GitOps repository: owner/name, or a git URL or path |
| `gitops.host` | `$CI_SERVER_HOST` in GitLab CI/CD, else `github.com` | the host of an owner/name `repo` |
| `gitops.ref` | `main` | its branch |
| `gitops.user` | `oauth2` in GitLab CI/CD, else `x-access-token` | the user `$GIT_TOKEN` goes with |
| `gitops.author.name`, `.email` | `waas`, `waas@users.noreply.github.com` | who a delivery's commit is by |
| `gitops.attempts` | `3` | how many times a delivery tries its push |
| `services.from` | `gitops` | where the services file is: `gitops` (the GitOps repository) or `repository` (this one) |
| `services.dir` | `services` | its directory there |
| `services.file` | the repository's name | the repository's own services file, such as `services/shop.yaml` |
| `services.local` | `services.yaml` | the repository's own block of services, at its root: [how its services are made](services-file.md#a-repositorys-block) |
| `services.catalog` | `services` | the catalog a repository without its own file is looked up in, such as `services/services.yaml` |
| `registry` | `$ARTIFACT_REGISTRY` | where images go, registry/path |
| `deliver.promote` | `true` | `false` always builds, never promotes |
| `deliver.compare` | `github` in GitHub Actions, else `git` | how commits are compared, for promotion and `build.paths` |
| `deliver.signing.key` | | sign with this cosign key reference ([Signing](#signing)) |
| `deliver.signing.keyless.enabled` | `false` | sign keyless, with the CI's OIDC identity |
| `deliver.signing.keyless.identity`, `.issuer` | any of the repository's GitHub workflows, GitHub Actions' | whose keyless signatures a promotion trusts |
| `deliver.signing.sbom` | `true` | `false` signs without attesting each image's SBOM |
| `notify.mention` | | who a notice calls: `@channel`, `@here`, or a Slack id |
| `notify.always` | `false` | notify even when nothing changed and nothing failed |
| `dashboards.gitops.name`, `.url` | | the GitOps controller's link to the delivery's app ([Dashboards](#dashboards)) |
| `dashboards.deliveries.name`, `.url`, `.service_link` | | where deliveries are recorded and linked ([Dashboards](#dashboards)) |

What changes run to run (the branch, the commit, the tag, which planned service `deliver` runs, `--result`) is a flag. Secrets are never in the file: waas reads them from its environment, as [the environment reference](environment.md) lists.

## Dashboards

`dashboards` are where a delivery can be seen. Each delivery's summary, and each service's line in the notice, links them:

> **Argo CD live deployment:** [backend in staging](https://argocd.acme.dev/applications/argocd/backend-staging)
> **Grafana deliveries:** [api-staging in staging](https://grafana.acme.dev/d/deliveries?var-service=api-staging&var-env=staging)

```yaml
dashboards:
  gitops:
    name: Argo CD        # or Flux, or anything: the link's label
    url: "https://argocd.acme.dev/applications/argocd/{app}-{environment}"
  deliveries:
    name: Grafana        # the link's label
    url: https://metrics.acme.dev/deliveries
    service_link: "https://grafana.acme.dev/d/deliveries?var-service={service}&var-env={environment}"
```

- **`gitops`** is the GitOps controller's view of the app the delivery wrote: `url` is a template of `{environment}`, `{app}` (the values file's name, `backend` for `backend.yaml`) and `{service}`. A service with `write: false` writes no app, so it has no such link.
- **`deliveries`** is where each delivery that changed something or failed is recorded, and seen: a system that keeps them, `name` its label. The record is POSTed to `url` as it is ([Recording deliveries](environment.md#recording-deliveries)); the link is `service_link`, a template of `{service}`, `{environment}`, `{status}`, `{image_tag}`, `{commit}` and `{run_id}`, else the `url` the endpoint answers with.

Every URL is an http or https address, or the file is refused. The same file works in any CI: only the secret a record signs in with (`WAAS_API_KEY`, else the CI's OIDC token) is the environment's. A link a CI masked (`***/…`, when the URL is also a secret's value) is left out of the summary, with a warning, rather than linking the run's own page.

## Signing

`deliver.signing` signs every image waas builds or promotes, with [cosign](https://github.com/sigstore/cosign), by digest, before its tag is written. Set it in the GitOps repository's `waas.yaml`, for every repository: a service repository has no `waas.yaml` to change it in.

```yaml
deliver:
  signing:
    keyless: { enabled: true }     # or: key: gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>
```

- **Keyless** signs with the CI's OIDC identity: in GitHub Actions the job's token (`id-token: write`), elsewhere `$SIGSTORE_ID_TOKEN` (in GitLab, an `id_tokens` entry with the audience `sigstore`). Key and keyless together are refused when the file is read. A signature is trusted when a workflow of the same repository made it; `identity` (a regular expression of the signing workflows) and `issuer` narrow it, and delivering from GitLab, set them to GitLab's. Each signature is recorded in Sigstore's public transparency log; for private repositories, prefer a key.
- **A key** (any cosign key reference) keeps signatures in the registry, with nothing in a public log. The delivery's credentials need to sign with it. A key file is the private key, its password in `$COSIGN_PASSWORD`; a promotion verifies with its public half.

**Every signed image carries its SBOM.** After signing, `deliver` has [Trivy](https://trivy.dev) read the pushed image's SBOM from the registry, in CycloneDX, and attests it with `cosign attest --type cyclonedx`, signed the same way (a promoted image gets its own). Without its attestation nothing is delivered. `sbom: false` turns it off, where attesting costs too much; `--sbom=false` does too. The CI installs Trivy when the plan signs with an SBOM (the GitHub action and the GitLab template do); elsewhere `trivy` must be on `PATH`.

```yaml
deliver:
  signing:
    key: gcpkms://…
    sbom: false                    # sign, without the SBOM
```

From the GitOps repository to the cluster, an admission controller that reads cosign signatures (Kyverno's `verifyImages`, Sigstore's policy-controller) can refuse unsigned images, with the same key or identity, and require the SBOM attestation (`cosign verify-attestation --type cyclonedx`).
