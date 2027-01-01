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

Discover development commands with `just --list`.
Use `just test-dev` for fast race-enabled package tests or
provide individual package paths, for example
`just test-dev ./internal/acceptance/guest`.

Use the repository's [qualification skill](.agents/skills/hvc-qualification/SKILL.md)
for independently qualified development milestones.
Run focused RED, GREEN and Boundary phases before the
complete milestone qualification. Commit qualified milestones
using `just qualification-commit EVIDENCE MESSAGE` and
publish them separately using `just push EVIDENCE`.

The [qualification runner module](tools/qualification/README.md)
documents the manifest, lifecycle, evidence, and file operations.

Project qualification policy is configured through
[qualification.toml](qualification.toml).
It declares the evidence directory, Go test and subprocess
timeouts and canonical commands.
The ordered quality gates and cache permissions are
declared in [quality-gates.toml](quality-gates.toml).

Each milestone uses the committed baseline profile.
Changes to the profile become effective for later milestones
after integration, not for the milestone qualifying those
changes.

Milestones support declared additions, modifications, and
deletions. Moves and renames use a deletion and an addition.
Declare these operations before starting the qualification
session. Do not remove independent regression or Boundary
files belonging to the current milestone.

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
nix develop --no-update-lock-file .#docs --command just verify-all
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

Use the individual `just verify-*` recipes for focused
quality gate execution.

Gate implementations are organized into independently
executable modules under `tools/quality_gates`.

See the [quality gate module](tools/quality_gates/README.md)
for ownership, declarative orchestration, and cache policy.

Local developers may explicitly select `just verify-all-cached`
or `just qualification-final-cached EVIDENCE` to reuse a
previously successful canonical Go test gate when its complete
input and evidence identities remain valid.

Cached milestone finalization must also be enabled by the
committed qualification profile. The separate cache profile
controls result acquisition, storage and invalidation.

See the [local qualification cache](tools/qualification_cache/README.md)
for configuration, cache granularity and trust boundaries.
Native Go package-cached development tests do not establish
canonical qualification evidence.

Coverage artifacts are generated under `dist/coverage`.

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
