# The security model

waas is a CLI that runs in your CI. It has no server, no database and no access to your cluster, and it uses the credentials your CI gives the job. This page says what those are, what a repository can and can't do with them, and where the real boundary is.

## What a delivery holds

| Credential | For | Held by |
|---|---|---|
| `GIT_TOKEN` | read the GitOps repository, and write image tags to it | the delivery job |
| Registry credentials | push images (and sign them) | the delivery job |
| The CI's OIDC identity, or a key | sign images and attest their SBOMs | the delivery job |
| A Slack or metrics endpoint | notices and delivery records | the notify and deliver jobs |

## Who says what

The platform owns the GitOps repository: the catalog, the policy and `waas.yaml`. A service repository owns only how its services are built and tested.

| The platform says | A repository says |
|---|---|
| which services a repository may deliver | how each is built: `project`, `build`, `tests`, `needs` |
| where each goes: `environments`, `values`, `registry`, `pull_request`, `promote`, `write` | what its services share: `defaults` |
| signing, the policy, `waas.yaml` | |

A repository that sets what is the platform's, or a service the platform hasn't registered, is refused. A repository has no `waas.yaml` to change how waas runs.

## What the policy checks

The policy covers what a repository still controls: its Dockerfile's base images (`base_images`), the image (`image_scan`), and the clock (`blackout`, `delivery_windows`, checked again just before the GitOps write). Exceptions are the platform's, scoped to one repository, service, environment and rule, and they expire.

## Where the boundary is

waas's files can't stop a job that holds a write token from writing to the GitOps repository directly. The boundary is the credentials and the platform's workflow:

- **One workflow, the platform's.** Service repositories call a reusable workflow the platform owns, which decides what runs and which inputs exist, and gives secrets only to the delivery job.
- **A narrow token.** `GIT_TOKEN` writes the GitOps repository and nothing else, and isn't an administrator's.
- **Review where it matters.** `pull_request` writes production through a pull request; branch rules and `CODEOWNERS` on the GitOps repository protect the catalog, the policy and `waas.yaml`.
- **Pull requests run their code.** `waas build` builds the pull request's own code: give that job no credential that can publish, and remember that a fork's pull request gets no secrets.

## Supply chain

waas signs the images it delivers, and attests their SBOMs. The cluster verifies them at admission, with the controller you already use; waas doesn't. An imported image can be checked first with `import: { verify: … }`. A release's checksums are signed, `install.sh` verifies them, and `@vX.Y.Z` pins the CLI, the actions and the workflows together.

## What it doesn't protect against

- A stolen `GIT_TOKEN`, registry credential or signing identity.
- A compromised platform workflow: it is the boundary.
- Commands a repository's own tests and build run: they are code your CI runs, in the job you gave it.
- A registry tag when signing is off. A delivery rerun with `build.policy: if_not_present` takes the image at the tag, and without signing the tag is trusted as the registry holds it.
