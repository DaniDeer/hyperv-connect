# Agent Instructions

## Project

hyperv-connect is a lightweight networking and integration
connector for Windows hosts and Hyper-V Linux guests.

Its primary objective is transparent, reliable connectivity
for standard Linux applications and developer workloads.

Projects such as VPNKit, wsl-vpnkit, and Px provide useful
functional and architectural references. Their implementations
are not necessarily direct dependencies or architecture choices.

Prioritize application transparency, simplicity, reliability,
maintainability, secure defaults, and minimal dependencies.

The connector should provide user-configurable connectivity
rather than impose a fixed network access model.

Support restrictive network policies as well as explicitly
configured permissive profiles.

The connector is not an enterprise firewall, VPN replacement,
network security platform, or centralized policy enforcement
system.

Existing operating system, network, VPN, proxy, and
organizational security controls remain authoritative.

The core implementation must remain independent of individual
Linux distributions and application frameworks.

NixOS represents an initial integration use case, not a
restriction of the overall project architecture.

## Development Scope

The initial networking research has established the
selected implementation foundation.

Continue development through focused, independently
qualified project milestones.

Prioritize completion and qualification of the
single-VM implementation before concurrent multi-VM
development.

Preserve scalability by design, including independent
runtime ownership, bounded resources, and explicit
telemetry dependencies.

Do not treat milestone sequencing as removal of
existing product requirements.

Authorized internal enterprise connectivity remains
a core integration requirement alongside proxy-based
application access.

## Project Documentation

Use the following documents as the primary sources of
project context:

| Document | Responsibility |
| --- | --- |
| `README.md` | Project overview and current status |
| `docs/requirements.md` | Functional and non-functional requirements |
| `docs/architecture.md` | Architecture and design principles |
| `docs/evaluation.md` | Historical research and validation evidence |
| `docs/roadmap.md` | Development priorities and progress |
| `docs/adr/` | Architecture decisions |
| `tests/acceptance/README.md` | Native acceptance procedures |
| `tests/acceptance/COMPATIBILITY.md` | Compatibility and qualification evidence |
| `tests/acceptance/APPLICATION-COMPATIBILITY.md` | Application compatibility evidence |
| `.github/CI-CACHE.md` | CI cache policy and qualification |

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
- Prioritize representative developer workloads over artificial
  test scenarios once basic component feasibility is established.
- Distinguish implemented components from active runtime capabilities.
- Do not infer application compatibility from transport support alone.
- Reuse established regression tests instead of repeatedly
  rebuilding equivalent validation infrastructure.
- Preserve compatibility baselines for operating system and
  dependency updates.
- Prefer focused application acceptance over unnecessary
  experimental infrastructure.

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

### Development Tooling

- Use Nix for declarative environments and pinned dependencies.
- Use Just as a thin command interface.
- Prefer Bash for command orchestration, CI steps, builds,
  verification procedures, and straightforward maintenance.
- Use Python when structured data handling, complex validation,
  persistent state, or independently testable program logic
  provides a clear maintainability benefit.
- Prefer the Python standard library.
- Do not replace straightforward Bash scripts with Python
  without technical justification.
- Keep CI orchestration simple and delegate complex logic
  to independently qualified repository tooling.
- Preserve portability between local Linux development containers,
  GitHub Codespaces, and standalone Nix development environments.
- Do not assume Codespace-specific paths, user identities,
  filesystem capacities, or mount layouts.

Use `just nix-store-preview` to inspect eligible unreferenced
repository snapshots and `just nix-store-clean` for explicitly
requested targeted maintenance.

Never run destructive store maintenance automatically during
development qualification or CI.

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

### Canonical Quality Gates

Use the repository verification scripts from the
canonical development environment.

The complete quality gate is implemented by:

- scripts/verify-all.sh

Use the Nix-provided Just command interface for routine
quality gate execution.

Discover available recipes with `just --list`.

Execute individual quality gates using the corresponding
`just verify-*` recipe. Execute the complete qualification
using `just verify-all` within the documentation development
shell.

Just recipes delegate to the existing canonical scripts.
Do not duplicate quality gate implementation in recipes
or independently generated command sequences.

Keep gate implementations logically grouped and independently
executable under `tools/quality_gates`.

Declare canonical gate composition in `quality-gates.toml`.
Follow the [quality gate documentation](tools/quality_gates/README.md).

Enable generic gate caching only after independently
qualifying transitive inputs and runtime dependencies.
Cached milestone evidence requires committed baseline
authorization.

Individual verification responsibilities are:

| Script | Responsibility |
| --- | --- |
| verify-infrastructure.sh | Nix, shell, and workflow validation |
| verify-formatting.sh | Go formatting and imports |
| verify-code.sh | Builds, static analysis, and extended linting |
| verify-tests.sh | Race-enabled regression and coverage |
| verify-security.sh | Vulnerability verification |
| verify-documentation.sh | Documentation and generated-site validation |

Run relevant focused checks during implementation.
Use `just test-dev` for optional package-cached feedback,
but never as a replacement for fresh qualification phases.

Run the complete canonical quality gate before
qualifying a milestone for integration.

Use the pinned Go compiler with GOTOOLCHAIN set
to local.

Do not weaken lint configuration, security checks,
or test assertions to obtain a successful result.

Use narrowly scoped lint exceptions only with a
documented technical justification.

### Declarative Qualification Phases

Use the declarative qualification runner for independently
qualified Go development milestones.

Use the repository skill
[HVC qualification workflow](.agents/skills/hvc-qualification/SKILL.md)
for this process. Adapt its manifest template to the individual
milestone instead of generating repetitive qualification scripts.

Follow the [qualification runner documentation](tools/qualification/README.md)
for supported file operations and evidence contracts.

Declare additions, modifications, and deletions explicitly.
Represent file moves using a deletion and an addition.
Never delete the current milestone's protected regression
or Boundary test evidence.

- `just qualification-start MANIFEST`
- `just qualification-red EVIDENCE`
- `just qualification-green EVIDENCE`
- `just qualification-boundary EVIDENCE`
- `just qualification-final EVIDENCE`
- `just qualification-final-cached EVIDENCE`

Establish the qualification session from a clean baseline
before creating milestone-specific source files.

Project qualification policy is declared in
`qualification.toml`. Gate order, scripts and cache
permissions are declared in `quality-gates.toml`.
Bind both configurations to the committed baseline
throughout the qualification lifecycle.

A proposed profile change must be qualified under the
previous committed policy. The new policy becomes effective
in subsequent qualification sessions after integration.

Do not bypass missing profile identities or introduce
implicit project configuration fallbacks.

Preserve the independent RED regressions throughout the
session. Requalify GREEN after implementation corrections
before establishing new Boundary evidence.

Keep qualification manifests and execution evidence outside
the tracked source tree, under the evidence directory
declared by the committed project profile.

The hyperv-connect evidence directory is
`.git/hvc-qualification`.

Run the complete canonical quality gate before integration.
Focused qualification phases do not replace canonical
milestone qualification.

Use cached finalization only when permitted by the bound
qualification profile and explicitly selected for local
development qualification. The local cache may reuse the
canonical Go test gate after validating its complete input
identity, successful execution evidence, and coverage
artifact identities.

RED, GREEN, and Boundary regressions always execute.
Infrastructure, formatting, code, security, and documentation
gates always execute during milestone finalization.

Use `just verify-tests-cached require-hit` to independently
check an existing cache result without starting a new test
execution on a cache miss.

Configure local result caching through `qualification-cache.toml`.
Follow the [qualification cache module documentation](tools/qualification_cache/README.md)
for configuration and cache identity requirements.

Keep local qualification cache records within the declared
cache directory under `.git/`. Do not commit or publish them.
Hosted CI continues to execute `just verify-all` or its
canonical script without the local result cache.

### Native Acceptance

Cross-compilation does not establish native Windows
runtime compatibility.

Hosted Windows verification does not establish
real Hyper-V connectivity.

Use the canonical acceptance packaging script and
the documented native acceptance procedures for
relevant networking changes.

Acceptance packages must originate from a clean
committed source state.

Record binary identities and sanitized test evidence.

A successful partial regression suite must not
be represented as complete native acceptance.

### Observability

Preserve explicit logger and telemetry ownership.

Keep metric attribute cardinality bounded.

Do not introduce implicit exporters, network
listeners, or provider lifecycle dependencies.

Distinguish expected flow lifecycle outcomes from
operational failures.

Do not expose sensitive configuration, credentials,
or application payloads through diagnostics.

## Security and Network Policy

- Apply least privilege and secure defaults.
- Require explicit authorization of virtual machine connections.
- Preserve independent virtual machine network state.
- Keep network policy independent of transport implementation.
- Support declarative, user-configurable network policies.
- Support restrictive and explicitly permissive policy profiles.
- Keep TCP and UDP policy evaluation independent.
- Preserve default-deny behavior for unspecified policies.
- Enforce configured protocol and destination rules.
- Respect operating system and organizational security policies.
- Do not circumvent firewall, VPN, proxy, or network segmentation controls.
- Never commit credentials, secrets, or private configurations.
- Treat external input and guest requests as untrusted.
- Protect credentials and sensitive diagnostic information.
- Fail closed on VM authorization failure.
- Fail closed when runtime cleanup cannot be completed safely.

Connector policies define the connectivity that hyperv-connect
permits for a virtual machine.

They do not grant access that is prohibited by the underlying
operating system or network environment.

An explicitly permissive connector policy is a supported
configuration choice. It does not imply unrestricted network
access or exemption from external security controls.

Do not require individual destination allowlisting when a
user-configured broader policy satisfies the intended use case.

Do not introduce enterprise security platform functionality
without an explicit project requirement.

External connectivity must be evaluated using authorized
network environments and appropriate test destinations.

Distinguish successful connectivity from evidence of
organizational policy compliance.

Do not weaken existing security controls to make tests pass.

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

### Visual Documentation

Prefer diagrams over lengthy prose when documenting
architecture, component relationships, state transitions,
resource ownership, communication, and control flow.

Create Mermaid diagrams during architecture planning,
before implementing complex behavior.

Use appropriate diagram types:

- Flowcharts for architecture and decision logic.
- Sequence diagrams for communication and synchronization.
- State diagrams for lifecycle and state transitions.
- Tables for structured requirements, contracts, and results.

Keep diagrams version-controlled in Markdown.

Update affected diagrams together with implementation
and architecture changes.

Distinguish proposed architecture from implemented
and qualified behavior.

Avoid duplicating diagram content in lengthy prose.
Use accompanying text for rationale, constraints,
requirements, and limitations.

Do not introduce unnecessary diagrams for information
that is clearer in concise text.

Validate documentation and Mermaid integration using
the canonical documentation quality gate.

## Development Continuity

Use `docs/roadmap.md` as the authoritative source of
development priorities and outstanding work.

Before resuming development:

- Identify the current active milestone.
- Verify the repository branch and working tree state.
- Review the relevant requirements, architecture decisions,
  implementation, and compatibility baseline.
- Continue from the existing validated implementation.
- Do not reconstruct completed experiments from scratch.

At the end of a development milestone:

- Record completed and outstanding tasks in the roadmap.
- Record validation evidence and known limitations.
- Record relevant commit and CI references.
- Identify the next actionable development task.
- Document deferred maintenance and technical findings.
- Preserve historical compatibility baselines.
- Keep local test evidence and private configurations
  outside the public repository.

Use existing project documentation rather than creating
temporary milestone-specific planning documents.

A new agent should be able to resume development using
the repository documentation without requiring access
to previous conversations.

Do not mark a milestone as production-ready solely because
its experimental acceptance criteria have been satisfied.

## Git Workflow

Use the controlled milestone integration commands for
qualified development milestones:

- `just qualification-commit EVIDENCE MESSAGE`
- `just push EVIDENCE`

The commit command verifies qualification evidence,
baseline identity, authorized changes, staged content,
and committed content.

The push command independently verifies the qualified
commit and its configured upstream branch.

Commit and publication require separate explicit
authorization. Never publish automatically after a commit.

- Work on focused branches.
- Keep changes small and reviewable.
- Preserve unrelated working tree changes.
- Use Conventional Commits.
- Review staged changes before committing.
- Do not commit, push, merge, or release without explicit approval.
- Never rewrite published history or move release tags.
- Obtain review and successful required CI checks before merging.
- Preserve the exact source identity of qualification evidence.
- Treat release authorization as separate from merge authorization.
