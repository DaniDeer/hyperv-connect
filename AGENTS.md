# Agent Instructions

## Project

hyperv-connect is a lightweight connector for Windows hosts
and Hyper-V Linux guests.

Prioritize application transparency, simplicity, reliability,
security, and minimal dependencies.

The core implementation must remain independent of individual
Linux distributions and application frameworks.

NixOS represents an initial integration use case, not a
restriction of the overall project architecture.

## Project Documentation

Use the following documents as the primary sources of
project context:

| Document | Responsibility |
| --- | --- |
| `README.md` | Project overview and current status |
| `docs/requirements.md` | Functional and non-functional requirements |
| `docs/architecture.md` | Architecture and design principles |
| `docs/evaluation.md` | Technology evaluation and validation evidence |
| `docs/roadmap.md` | Development priorities and progress |
| `docs/adr/` | Architecture decisions |

Review the relevant documentation before introducing
architectural or behavioral changes.

Do not treat experimental implementations as established
production architecture.

## Architecture

- Evaluate existing solutions before implementing custom components.
- Prefer native operating system capabilities.
- Reuse established networking components.
- Avoid custom kernel drivers and network stacks.
- Prefer generic transport mechanisms over application-specific
  protocol implementations.
- Keep host and guest integration modular.
- Separate network transport from access policy.
- Separate core networking from distribution integration.
- Preserve independent virtual machine lifecycles.
- Preserve standalone Linux guest operation.
- Support reproducible builds and declarative configuration.
- Evaluate candidates against the documented requirements.
- Document significant architectural decisions in `docs/adr/`.

Do not select an architecture solely because an experimental
implementation already exists.

## Technology Evaluation

- Prioritize feasibility validation before production hardening.
- Define explicit objectives and acceptance criteria for experiments.
- Prefer small, focused, reproducible experiments.
- Distinguish component tests from integrated runtime validation.
- Avoid repeating completed validation without technical justification.
- Do not extrapolate TCP validation results to UDP or other protocols.
- Validate protocol-specific behavior independently.
- Record observed results, failures, and remaining limitations.
- Do not mark requirements as validated without supporting evidence.
- Do not present individual timing observations as benchmarks.
- Do not introduce production guarantees based on experimental limits.

When a fundamental feasibility requirement cannot be satisfied,
reassess the architecture before investing in further implementation.

## Development

- Use Go and the pinned Nix development toolchain.
- Use Dev Containers or `nix develop`.
- Prefer the Go standard library over external dependencies.
- Keep platform-specific code isolated.
- Use idiomatic Go and explicit error handling.
- Avoid unnecessary abstractions and premature optimization.
- Do not update dependencies without explicit justification.
- Preserve reproducible builds.
- Prefer upstream contributions over permanent dependency forks.
- Document the purpose and limitations of dependency patches.
- Keep experimental and production implementations clearly separated.

## Lifecycle and Resource Management

- Define explicit resource ownership.
- Use context propagation for cancellation.
- Bound connection, flow, and runtime resources.
- Coordinate concurrent operations and resource cleanup.
- Preserve protocol-specific transport semantics.
- Do not treat UDP datagrams as TCP byte streams.
- Prevent runtime reuse following incomplete cleanup.
- Do not assume that context cancellation terminates blocking
  operations that do not observe the context.
- Validate failure paths as well as successful execution paths.

## Quality

- Format and lint all changed code.
- Add tests for new behavior and bug fixes.
- Test concurrency-sensitive code with the race detector.
- Validate applicable Windows and Linux builds.
- Run applicable static analysis and vulnerability checks.
- Prefer deterministic tests over arbitrary timing assumptions.
- Validate integrated behavior when component tests are insufficient.
- Run documentation checks after documentation changes.
- Never disable quality checks merely to make CI pass.
- Report validation failures and untested behavior explicitly.

## Security

- Apply least privilege and secure defaults.
- Authenticate and authorize host-guest communication.
- Preserve virtual machine isolation.
- Respect operating system and organizational security policies.
- Never bypass firewall, VPN, proxy, or network segmentation controls.
- Never commit credentials, secrets, or private configurations.
- Never expose unrestricted forwarding or file access by default.
- Treat external input and guest requests as untrusted.
- Enforce explicit protocol and destination access policies.
- Protect credentials and sensitive diagnostic information.
- Fail closed on authorization failure.
- Fail closed when runtime cleanup cannot be completed safely.

External connectivity experiments require an authorized environment
and an explicitly defined connectivity scope.

Successful isolated networking does not establish authorization
for external network forwarding.

Do not weaken security controls to make connectivity tests pass.

## Documentation

- Write repository content in English.
- Keep documentation concise and accurate.
- Document decisions, requirements, and non-obvious behavior.
- Distinguish proposals from implemented and validated features.
- Distinguish experimental limitations from production requirements.
- Update relevant documentation when behavior changes.
- Keep requirements, architecture, evaluation, and roadmap consistent.
- Avoid duplicating detailed requirements across multiple documents.
- Do not claim production readiness without supporting evidence.

## Git Workflow

- Work on focused branches.
- Keep changes small and reviewable.
- Preserve unrelated working tree changes.
- Use Conventional Commits.
- Review staged changes before committing.
- Do not commit, push, merge, or release without explicit approval.
- Never rewrite published history or move release tags.
