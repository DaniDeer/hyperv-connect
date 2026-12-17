# Contributing

Contributions to hyperv-connect are welcome.

## Development Environment

The recommended development environment is GitHub Codespaces
or VS Code with Dev Containers.

The development toolchain is managed by Nix and initialized
automatically when the Dev Container is created.

For local development with Nix:

```sh
nix develop
```

To rebuild the Dev Container toolchain after dependency changes:

```sh
bash .devcontainer/bootstrap.sh
```

## Workflow

1. Open an issue for significant changes.
2. Create a focused branch.
3. Implement and test the changes.
4. Update relevant documentation.
5. Submit a pull request.

Use Conventional Commits and keep changes small and reviewable.

## Code Quality

- Follow idiomatic Go conventions.
- Prefer the standard library and native OS capabilities.
- Format, lint, and test changes before submission.
- Validate affected Windows and Linux code.
- Include security checks where applicable.

Hyper-V integration tests require a suitable Windows host
and Linux guest. A Codespace alone is not sufficient.

### Canonical Verification

Run the complete local quality gate before submitting
changes for integration:

```bash
nix develop --no-update-lock-file --command ./scripts/verify-all.sh
```

The canonical verification scripts cover:

| Quality gate | Scope |
| --- | --- |
| Infrastructure | Nix, shell scripts, and GitHub Actions |
| Formatting | Go formatting and imports |
| Code | Builds, static analysis, and extended linting |
| Tests | Race-enabled regression and coverage |
| Security | Go vulnerability verification |
| Documentation | Markdown, links, Zensical, and Mermaid |

Individual verification scripts may be used for
focused development iterations.

Coverage artifacts are generated under dist/coverage.

### Continuous Integration

GitHub Actions provides:

- Canonical Linux AMD64 quality verification.
- Native Linux ARM64 regression tests.
- Native Windows AMD64 regression tests.
- Reusable Nix integration validation.
- Scheduled vulnerability verification.
- Publication of validated project documentation.

The canonical Nix store cache reuses development
build inputs without replacing verification.

Pull requests are subject to configured repository
protection, required CI checks, and review.

Automated CodeRabbit review complements rather than
replaces maintainer review and technical qualification.

### Native Hyper-V Acceptance

Relevant networking, transport, dependency, and
runtime lifecycle changes require native acceptance.

Build acceptance artifacts from a clean committed
source state:

```bash
nix develop --no-update-lock-file --command ./scripts/build-acceptance.sh
```

Follow the [Hyper-V Acceptance Runbook](tests/acceptance/README.md)
for Windows regression, guest networking, external
forwarding, recovery, and controlled shutdown.

Preserve the exact tested source and binary identities.

Hosted CI and cross-builds do not replace native
Hyper-V acceptance.

Keep private test configurations, generated binaries,
and unsanitized acceptance evidence outside version
control.

## Architecture

Evaluate existing solutions before introducing new dependencies
or custom implementations.

Document significant architectural decisions in `docs/adr/`.

## Security

Report vulnerabilities according to [SECURITY.md](SECURITY.md).

## License

Contributions are licensed under the project's
[Apache License 2.0](LICENSE).
