# Agent Instructions

## Project

hyperv-connect is a lightweight connector for Windows hosts
and Hyper-V Linux guests.

Prioritize application transparency, simplicity, reliability,
and minimal dependencies.

## Architecture

- Evaluate existing solutions before implementing custom components.
- Prefer native operating system capabilities.
- Avoid custom kernel drivers and network stacks.
- Keep host and guest integration modular.
- Preserve standalone Linux guest operation.
- Document significant architectural decisions in `docs/adr/`.

## Development

- Use Go and the pinned Nix development toolchain.
- Use Dev Containers or `nix develop`.
- Prefer the Go standard library over external dependencies.
- Keep platform-specific code isolated.
- Use idiomatic Go and explicit error handling.
- Avoid unnecessary abstractions and premature optimization.
- Do not update dependencies without explicit justification.

## Quality

- Format and lint all changed code.
- Add tests for new behavior and bug fixes.
- Test concurrency-sensitive code with the race detector.
- Validate Windows and Linux builds.
- Run applicable security and vulnerability checks.
- Never disable quality checks merely to make CI pass.

## Security

- Apply least privilege and secure defaults.
- Authenticate and authorize host-guest communication.
- Respect operating system and organizational security policies.
- Never commit credentials, secrets, or private configurations.
- Never expose unrestricted forwarding or file access by default.
- Treat external input and guest requests as untrusted.

## Documentation

- Write repository content in English.
- Keep documentation concise and accurate.
- Document decisions, requirements, and non-obvious behavior.
- Distinguish proposals from implemented and validated features.
- Update relevant documentation when behavior changes.

## Git Workflow

- Work on focused branches.
- Keep changes small and reviewable.
- Use Conventional Commits.
- Do not commit, push, merge, or release without explicit approval.
- Never rewrite published history or move release tags.
