# Contributing

waas is small on purpose: it builds a consistent delivery control plane out of what already exists (your CI, Git, your registry and your controller). A change fits when it uses one of those, and doesn't add a server, a database or a new thing to run.

- **Start with an issue** for a new field, command or policy, so we can agree it belongs.
- **A fix comes with a test** that shows the case. `make check` must pass; `make e2e` when a delivery changes.
- **Decisions are in Go**, in `internal/`, with tests. The workflows only call the CLI.
- **Docs move with behavior:** update the reference page, and add a line to `CHANGELOG.md` under *Unreleased*, marking a breaking change.
- **Commit titles** start `feat:`, `fix:`, `docs:` or `chore:`.

[Developing waas](docs/develop.md) has the layout, the build and how a release is made. Report vulnerabilities privately: see [SECURITY.md](SECURITY.md).
