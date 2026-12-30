# Roadmap

## Current Development Status

The project transition and observability integration are
complete and merged on `main`. The repository has reproducible
builds, canonical quality gates, native acceptance procedures,
and a reviewed development workflow.

The initial development scope prioritizes secure and
reliable single-VM connectivity.

Concurrent multi-VM operation remains a subsequent
development milestone.

No production release is currently available.

## Research Baseline

The qualified research implementation is recorded at
source revision:

`58819adf77e0ac66d709ba3a0e9367927fb4a705`

The research acceptance documentation is recorded at:

`bb59de0431e7b8a672d47ed3b06c8c781af3b603`

The research baseline includes:

- Native Hyper-V socket transport.
- VM authorization and network policies.
- Isolated IPv4 networking.
- Native DHCP and host address resolution.
- External TCP and UDP forwarding.
- Protocol-specific flow admission.
- Runtime cancellation and controlled cleanup.
- Persistent TAP and managed guest integration.
- Local audit and telemetry instrumentation.
- Native TCP and UDP research acceptance.

See the [Technology Evaluation](evaluation.md) for
historical research evidence.

The complete previous
[research roadmap](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/docs/roadmap.md)
remains preserved in Git history.

Incomplete research tasks remain subject to subsequent
implementation, qualification, or explicit disposition.

## Completed Milestone: Project Transition

| Milestone | Scope | Status |
| --- | --- | --- |
| PT-01 | Research checkpoint | Completed |
| PT-02 | Canonical project structure | Completed |
| PT-03 | Build and quality gate infrastructure | Qualified |
| PT-04 | Project documentation | Completed |
| PT-05 | Native Windows and Hyper-V acceptance | Completed |
| PT-06 | Pull request review and hosted CI | Completed |
| PT-07 | Establish qualified baseline on main | Completed |

### Project Transition Acceptance

- [x] Establish the canonical root Go module.
- [x] Preserve historical research and qualification evidence.
- [x] Establish the reproducible development toolchain.
- [x] Establish all six canonical quality gates.
- [x] Qualify local Linux and Windows static analysis.
- [x] Qualify race-enabled regression tests.
- [x] Qualify local vulnerability verification.
- [x] Qualify the Nix guest integration checks.
- [x] Qualify local documentation infrastructure.
- [x] Complete project documentation.
- [x] Complete transitioned Windows build acceptance.
- [x] Complete native Hyper-V TCP and UDP acceptance.
- [x] Validate runtime shutdown and recovery.
- [x] Record sanitized acceptance evidence.
- [x] Complete hosted CI qualification.
- [x] Complete owner review and automated review disposition.
- [x] Establish the qualified baseline on main.

## Subsequent Development Milestones

### Observability Integration

| Milestone | Scope | Status |
| --- | --- | --- |
| OBS-01 | Architecture decision and logging configuration | Completed |
| OBS-02 | Shared logging and resource lifecycle | Locally qualified |
| OBS-03 | Structured application logging | Locally qualified |
| OBS-04 | Dependency adapters and diagnostic privacy | Locally qualified |
| OBS-05 | Documentation and acceptance infrastructure | Completed |
| OBS-06 | Native Windows, Hyper-V, and performance acceptance | Completed |
| OBS-07 | Pull request review and final integration | Completed |

#### Implementation and Qualification

- [x] Integrate the released go-logx logging library.
- [x] Establish a shared host logging configuration.
- [x] Establish host, VM, and runtime identity contracts.
- [x] Migrate first-party runtime diagnostic logging.
- [x] Distinguish expected lifecycle events from failures.
- [x] Qualify logger ownership and resource cleanup locally.
- [x] Qualify file logging and delivery diagnostics locally.
- [x] Establish controlled dependency diagnostic adapters.
- [x] Establish controlled CLI bootstrap diagnostics.
- [x] Preserve bounded audit and metric attributes.
- [x] Define trace correlation and export boundaries.
- [x] Document the implemented observability architecture.
- [x] Update native structured JSON acceptance tooling.
- [x] Qualify representative performance and resource consumption.
- [x] Measure application observability component overhead.
- [x] Complete all canonical local quality gates.
- [x] Complete native Windows regression qualification.
- [x] Complete native Hyper-V connectivity regression.
- [x] Validate console and managed file logging on Windows.
- [x] Validate final metrics, runtime recovery, and shutdown.
- [x] Record sanitized native acceptance evidence.
- [x] Complete hosted CI and pull request review.
- [x] Establish the qualified observability baseline on main.

The automated native acceptance sequence was originally
qualified at revision `dfb23c0`.

Following pull request review corrections, the complete
native acceptance sequence passed again at revision
`c42c3edc0faf447943ab0bbb5146a286b60b7885` on 2026-12-20
(tree `cc4802d7527fe02c30c690420457b97c41d1e605`). The PR #6
head was then integrated at `5bbd98edb68cf267122ee09462c7d85f754188f3`
(tree `363108d509fd52ae2be09c92c0ae95ec172589fc`). Merged-main
workflow `50671966306` passed all CI jobs and published the
validated documentation artifact to Pages.

See the [Final Observability Review Requalification](evaluation.md)
for the final sanitized acceptance record.

See the [Observability Integration Qualification](evaluation.md)
for the sanitized acceptance record, automation qualification
history, and remaining limitations.

Native performance qualification is recorded at revision
`8b83439`.

See the [Observability Performance Qualification](evaluation.md)
for the measured throughput, latency, instrumentation overhead,
host resource consumption, and qualification limitations.

OBS-07 covers the final canonical local quality gates,
hosted CI, security review, pull request review, and integration.

Long-duration resource qualification and complete native
telemetry overhead comparison remain future evaluation tasks.

The application owns logging and telemetry configuration.

The implementation must not expose credentials, packet
payloads, or sensitive enterprise configuration through
operational diagnostics.

External telemetry exporters and production trace
correlation remain separate development decisions.

Concurrent multi-VM scaling remains outside the current
milestone.

### Runtime Lifecycle and Resource Hardening

The deep repository review identified remaining lifecycle
accounting and runtime capacity requirements.

| Milestone | Scope | Status |
| --- | --- | --- |
| HVC-DR01.4 | Runtime lifecycle accounting and service failure propagation | Native functional checks passed |
| HVC-DR01.5 | Configurable resource capacity envelope | Native capacity scenarios passed |
| HVC-DR01.6 | Integrated native requalification | Functional checks passed; evidence follow-up open |

#### Lifecycle Accounting

Tracked by [issue #10](https://github.com/DaniDeer/hyperv-connect/issues/10).

- [x] Preserve runtime cancellation causes.
- [x] Propagate unexpected internal service termination.
- [x] Account for TCP callbacks before asynchronous dispatch.
- [x] Preserve upstream callback and session limits.
- [x] Account for synchronous UDP dispatch operations.
- [x] Qualify delayed callback and blocked completion failures.
- [x] Qualify real gVisor and DNS service behavior.
- [x] Document the runtime lifecycle architecture decision.
- [x] Complete canonical and hosted integration qualification.
- [x] Complete native Windows and standard Hyper-V acceptance.
- [x] Validate managed transport recovery with occupied forwarding resources.
- [ ] Resolve native shutdown diagnostic evidence correlation.

See [ADR-0009](adr/0009-runtime-lifecycle-accounting.md)
for the implementation contract and remaining limitations.

#### Runtime Capacity

Tracked by [issue #13](https://github.com/DaniDeer/hyperv-connect/issues/13).

- [x] Define the configurable single-runtime resource envelope.
- [x] Implement configurable TCP and UDP admission limits.
- [x] Bound internal service connections and request workers.
- [x] Implement shared DNS lookup capacity.
- [x] Implement runtime-owned synchronous DHCP processing.
- [x] Qualify saturation and capacity recovery behavior.
- [x] Qualify combined runtime shutdown under saturation.
- [x] Document the resource capacity architecture decision.
- [x] Complete canonical and hosted integration qualification.
- [ ] Qualify representative resource consumption.
- [x] Validate controlled native capacity and forwarding scenarios.
- [x] Validate native TCP and UDP cancellation under saturation.
- [ ] Qualify the updated diagnostic correlation on native Windows/Hyper-V.
- [x] Implement deterministic automation for the full saturation, rejection, readmission, and local service-capacity probe sequence in PR #19.
- [ ] Execute the automated capacity mode on the owner-operated native Windows/Hyper-V environment and accept its retained evidence.

See [ADR-0010](adr/0010-runtime-resource-capacity.md)
for the resource settings, ownership contract,
and qualification boundaries.

The remaining native qualification and capacity-probe
automation qualification work is tracked by
[issue #18](https://github.com/DaniDeer/hyperv-connect/issues/18).

Concurrent multi-VM implementation remains deferred until
the intended single-VM scope is qualified.

### Native Acceptance CLI

The native acceptance infrastructure is being migrated
to a shared Go implementation as specified in
[ADR-0011](adr/0011-native-acceptance-cli.md).

The migration addresses acceptance-tooling complexity
and synchronization failures without changing production
networking behavior or weakening qualification requirements.

| Milestone | Scope | Status |
| --- | --- | --- |
| HVC-AT02.1 | Architecture and acceptance contracts | Architecture accepted |
| HVC-AT02.2 | CLI and configuration foundation | Implemented |
| HVC-AT02.3 | Typed evidence validation | Implemented and development-qualified |
| HVC-AT02.4 | Native network probes | Implemented and guest-integrated; actual runtime qualification pending |
| HVC-AT02.5 | Platform lifecycle management | Host and guest lifecycle implemented; actual runtime qualification pending |
| HVC-AT02.6 | Acceptance orchestration | Native host, guest, and verify handlers development-qualified |
| HVC-AT02.7 | Build and acceptance packaging | Native Windows and Linux packaging development-qualified |
| HVC-AT02.8 | Behavioral equivalence qualification | Standard offline integration passed; complete equivalence pending |
| HVC-AT02.9 | Native standard and capacity acceptance | Actual Windows and Hyper-V qualification pending |
| HVC-AT02.10 | Legacy tooling retirement and integration | Planned |

#### Declarative Acceptance Framework

The accepted refinement is defined in
[ADR-0012](adr/0012-declarative-acceptance-framework.md).

| Milestone | Scope | Status |
| --- | --- | --- |
| HVC-AT02.6.1 | Framework architecture and contracts | Accepted |
| HVC-AT02.6.2 | Declarative plan and result model | Planned |
| HVC-AT02.6.3 | Execution, timing, and finalization | Planned |
| HVC-AT02.6.4 | Structured reporting and native console adapters | Planned |
| HVC-AT02.6.5 | Host scenario migration | Planned |
| HVC-AT02.6.6 | Guest scenario migration | Planned |
| HVC-AT02.6.7 | Offline verification scenario migration | Planned |
| HVC-AT02.6.8 | Integrated framework equivalence qualification | Planned |

Complete this refinement before resuming actual standard
and capacity system acceptance.

Framework development uses focused RED, GREEN, and Boundary
regressions during individual implementation phases.

Complete applicable qualification is consolidated at the end
of each coherent development milestone, followed by a
qualified source commit.

Optional go-logx and OpenTelemetry integration is considered
within the reporting and observability milestone where
concrete requirements justify its implementation.

The existing acceptance implementation remains available
as a behavioral and historical qualification reference.

The migration must preserve its positive and negative
acceptance contracts, independent process exit evidence,
and strict structured lifecycle validation.

Legacy tooling is removed only after its required
functionality has a qualified replacement.

Issue #18 and the integrated native qualification remain
open until complete native acceptance succeeds.

### Enterprise DNS Integration

- [ ] Define supported host-managed and guest-managed DNS modes.
- [ ] Define declarative DHCP DNS adoption settings.
- [ ] Support explicitly configured guest DNS servers.
- [ ] Preserve native host resolver integration.
- [ ] Enforce authorized DNS destination policies.
- [ ] Validate positive and negative DNS responses.
- [ ] Validate configured resolver fallback.
- [ ] Validate authorized internal namespace resolution.
- [ ] Validate resolver recovery and split DNS behavior.
- [ ] Qualify downstream developer platform configuration.

Native IPv4 UDP forwarding is already implemented and
research-qualified.

Complete enterprise name resolution remains a separate
integration and acceptance requirement.

Company-specific resolver addresses and namespace
configuration belong to the consuming platform.

### Managed Runtime Lifecycle

- [ ] Complete managed guest forwarder runtime acceptance.
- [ ] Qualify persistent TAP readiness under Hyper-V.
- [ ] Validate managed service startup and shutdown.
- [ ] Define the supported Windows host startup model.
- [ ] Validate non-administrative daily operation.
- [ ] Validate host and guest restart recovery.
- [ ] Validate recovery after network and VPN changes.
- [ ] Assess remaining cancellation and cleanup limitations.
- [ ] Validate failure handling during incomplete cleanup.
- [ ] Evaluate Windows service integration where required.

### Developer Platform Integration

- [ ] Integrate the qualified hyperv-connect components.
- [ ] Preserve declarative installation and offline updates.
- [ ] Preserve existing authentication and secret management.
- [ ] Validate authorized proxy and native application access.
- [ ] Validate enterprise DNS configuration.
- [ ] Validate Git, Nix, and Go development workflows.
- [ ] Validate proxy continuity and network readiness.
- [ ] Validate Docker daemon and container networking.
- [ ] Establish explicit container trust configuration.
- [ ] Validate representative managed developer workloads.
- [ ] Validate rollback and recovery procedures.

Application authentication and organization-specific
configuration remain outside hyperv-connect.

### Initial Versioned Release

The first versioned release must have an explicitly
defined and qualified support scope.

Release preparation includes:

- Documented installation and configuration procedures.
- Documented supported capabilities and limitations.
- Implementation and dependency security review.
- Representative performance and resource qualification.
- Native Windows and Hyper-V acceptance.
- Reproducible build and release artifacts.
- Successful canonical and hosted quality gates.
- User documentation and release changelog.
- Explicit release owner authorization.

A versioned release does not establish fulfillment
of all long-term product requirements.

## Subsequent Product Expansion

The following capabilities remain part of the development
and qualification backlog:

| Area | Remaining scope |
| --- | --- |
| Multi-VM | Concurrent isolated runtime operation |
| Resource management | Configurable limits and sustained load qualification |
| Lifecycle | Bounded cancellation and failure-path qualification |
| Protocols | QUIC, HTTP/3, and broader DNS support |
| IPv6 | Forwarding and destination policy evaluation |
| Compatibility | Additional distributions and application workloads |
| Performance | Throughput, latency, CPU, and memory benchmarks |
| Operations | Deployment, updates, and broader recovery scenarios |
| Optional integration | Host-guest services and artifact transfer |

The [Requirements](requirements.md) remain authoritative
for required and optional product capabilities.

The [Architecture](architecture.md) documents implemented
contracts and known limitations.

## Dependency and Upstream Maintenance

- Evaluate adoption of upstream TAP persistence changes.
- Track unresolved upstream transport limitations.
- Review unreachable dependency vulnerability findings.
- Maintain the pinned and patched Go toolchain.
- Remove temporary security inputs when compatible
  patched versions become available.
- Requalify relevant components after dependency changes.

Dependency maintenance must preserve implemented
architecture and security contracts.

## Development Continuity

Development proceeds through focused implementation
and qualification milestones.

Each milestone must:

1. Define its intended scope and acceptance criteria.
2. Preserve existing architectural and security contracts.
3. Implement and qualify the relevant changes.
4. Record limitations and qualification evidence.
5. Update the active roadmap and documentation.
6. Obtain the required review and integration authorization.

Do not repeat completed research without a documented
technical reason.

Preserve historical evidence and record new results
against the exact tested implementation revision.

Product release and production readiness remain separate
decisions.
