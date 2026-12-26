# Security policy

## Reporting a vulnerability

Please report it privately, not in a public issue: use **Report a vulnerability** under this repository's Security tab (<https://github.com/intentd/waas/security/advisories/new>). Say what you found, how to reproduce it, and which version. We aim to acknowledge a report within a week, and to tell you when it's fixed.

## Supported versions

waas is before 1.0: fixes go to the latest release.

## Scope

In scope: the `waas` CLI, its release binaries, `install.sh`, and the actions, workflows and templates in this repository. How waas is meant to be deployed, and what it does and doesn't protect, is in [the security model](docs/security.md).

Out of scope: a token or registry credential you gave a job that you shouldn't have, and vulnerabilities in the tools waas calls (Docker, cosign, Trivy, jig): report those upstream.

## Verifying a release

A release's `checksums.txt` is signed with cosign, keyless, by this repository's release workflow, and `install.sh` verifies it before installing. Pin `@vX.Y.Z` to pin the CLI, the actions and the workflows together.
