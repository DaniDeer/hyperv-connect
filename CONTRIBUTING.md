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

## Architecture

Evaluate existing solutions before introducing new dependencies
or custom implementations.

Document significant architectural decisions in `docs/adr/`.

## Security

Report vulnerabilities according to [SECURITY.md](SECURITY.md).

## License

Contributions are licensed under the project's
[Apache License 2.0](LICENSE).
