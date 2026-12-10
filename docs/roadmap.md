# Roadmap

## Current Development Status

### Completed Milestone

Stage 10.1 – Declarative Guest Networking

- Status: completed for the defined experimental scope.
- Completion date: 2026-12-06.
- Branch: `research/networking-evaluation`.
- Tested source revision:
  `8568644e6f7784a600eacda1bec4258e6a0aa10e`.
- Nix integration CI run: 47658537508 — successful.
- All 30 automated guest module evaluation checks passed.
- Signed incremental offline deployment validated.
- Successful boot into the updated NixOS system.
- Declarative persistent TAP provisioning validated.
- Native DHCP, routing, and DNS configuration validated.
- Network configuration cleanup after carrier loss validated.
- Automatic network configuration recovery after manual
  guest forwarder restart validated.
- Declarative authentication proxy integration validated.
- Declarative Nix daemon proxy configuration validated.
- Authorized HTTP, HTTPS, and Nix binary cache access validated.
- Authentication proxy continuity across transport interruption
  and recovery validated.

The operating system manages network configuration and
its lifecycle independently of the guest forwarder.

Managed forwarder process startup and supervision have
been implemented during Stage 10.2.

Integrated managed lifecycle acceptance remains pending.

See [Technology Evaluation](evaluation.md) for detailed
acceptance results and remaining limitations.

### Guest Forwarder Persistence Hardening

- Status: implementation, local validation, and remote CI completed.
- Validation date: 2026-12-07.
- Upstream contribution:
  [gvisor-tap-vsock PR #799](https://github.com/containers/gvisor-tap-vsock/pull/799).
- Empty interface names rejected when persistence is enabled.
- Interface name allocation templates rejected when persistence is enabled.
- Interface names longer than 15 bytes rejected when persistence is enabled.
- All three upstream review corrections published with DCO sign-off.
- Local gvforwarder v0.9.1 patch synchronized.
- Exact source applicability validation without reported offsets.
- Successful Nix package construction.
- All 22 automated guest forwarder CLI checks passed.
- ASCII and UTF-8 interface name boundary validation passed.
- Startup compatibility without persistence validated.
- All 30 existing guest network evaluation checks passed.
- Combined local validation baseline: 52 successful automated checks.
- Cross-architecture flake evaluation succeeded.
- Existing Nix integration CI workflow extended.
- Nix integration CI run: 47790486008 — successful.
- Validated source revision:
  `d0fd10d842c457fb39f0fdea382c92ad7e92f402`.
- Upstream version, source hash, and locked dependencies preserved.

The corrected executable has not yet been practically
validated under Hyper-V.

Native aarch64-linux execution and final upstream
acceptance remain pending.

Practical runtime acceptance will be combined with
Stage 10.2 managed guest lifecycle integration.

See [Technology Evaluation](evaluation.md) for detailed
validation results and executable identity.

### Previous Milestones

#### Stage 9 – Real-World Application Compatibility

- Status: completed for the defined experimental scope.
- Completion date: 2026-12-06.
- Branch: `research/networking-evaluation`.
- Tested source revision:
  `46a8a7605a6f72c26544c229198ff03d3a4ba810`.
- Runtime startup acceptance: 12 checks passed.
- HTTP and HTTPS application connectivity validated.
- Authorized CNTLM upstream proxy connectivity validated.
- Git repository discovery and cloning validated.
- Nix package provisioning and pinned development
  environments validated.
- Go module retrieval and integrity verification validated.
- Nine internal Go test packages passed inside the guest.
- Container registry access and OCI image retrieval validated.
- No networking implementation changes were required
  during application acceptance.

The existing generic TCP forwarding architecture supports
the evaluated developer workflows without application-specific
networking implementations.

Application-specific configuration remains the responsibility
of the guest operating system and its managed services.

The experimental implementation is not yet a production
release.

#### Stage 8 – Declarative Hyper-V Networking Evaluation

- Status: completed for the defined experimental scope.
- Completion date: 2026-12-05.
- Branch: `research/networking-evaluation`.
- Reference commit:
  `b23869743671befc26b5a06346d6022b22b364b3`.
- GitHub Actions run: 47532261785 — successful.
- Internal regression: nine packages passed with race detection.
- Windows regression: 22 top-level tests passed.
- Final acceptance: 42 checks passed, zero failed,
  and three intentional skips.
- Validated Go toolchain: 1.26.11.

Stage 8 established the experimental foundation for
declarative VM authorization, configurable network policies,
IPv4 gateway operation, DHCP, native host address resolution,
external TCP forwarding, and controlled runtime lifecycle
management.

### Active Milestone

Stage 10 – Declarative Platform and Lifecycle Integration

Objective: integrate the validated networking implementation
into a reproducible, declaratively managed developer platform.

#### Stage 10.1 – Declarative Guest Networking

- [x] Define the NixOS guest integration architecture.
- [x] Select systemd-networkd as the initial networking backend.
- [x] Reuse the existing declarative guest forwarder package.
- [x] Export a reusable NixOS module.
- [x] Implement declarative persistent TAP configuration.
- [x] Implement interface identity, MAC address, and MTU configuration.
- [x] Implement native networkd DHCP configuration.
- [x] Validate complete NixOS configuration evaluation.
- [x] Implement automated guest module evaluation checks.
- [x] Validate all 30 module checks on x86_64-linux.
- [x] Validate Nix integration CI execution.
- [x] Validate declarative deployment into a real Hyper-V guest.
- [x] Validate runtime TAP creation and interface properties.
- [x] Validate native DHCP, routes, and DNS integration.
- [x] Validate configuration persistence across guest reboots.
- [x] Preserve compatibility with offline system provisioning.
- [x] Validate network configuration cleanup after carrier loss.
- [x] Validate automatic DHCP, routing, and DNS configuration
      recovery after manual guest forwarder restart.
- [x] Validate signed incremental offline system deployment.

Status: completed within the defined experimental scope.

#### Stage 10.2 – Managed Guest Lifecycle

Status: implementation and local validation completed.
Integrated runtime acceptance remains pending.

Implementation and local validation date: 2026-12-07.

The operating system manages persistent TAP provisioning
and network configuration recovery.

The optional managed service provides guest forwarder
process supervision without duplicating networkd
responsibilities.

See [ADR 0006](adr/0006-managed-guest-forwarder-lifecycle.md)
for the managed lifecycle architecture decision.

##### Implementation

- [x] Implement a managed guest forwarder systemd service.
- [x] Preserve backward-compatible manual operation.
- [x] Keep managed operation disabled by default.
- [x] Define service startup and shutdown dependencies.
- [x] Integrate read-only TAP device readiness detection.
- [x] Avoid dependency on network-online.target during startup.
- [x] Validate interface identity and properties before attachment
      through the startup readiness helper.
- [x] Define restart policy and configurable restart delays.
- [x] Delegate managed unit instance supervision to systemd.
- [x] Avoid explicit TAP removal during service shutdown.
- [x] Keep network configuration under systemd-networkd ownership.
- [x] Distinguish process readiness from network connectivity.
- [x] Restrict service capabilities to CAP_NET_ADMIN.
- [x] Prevent additional privilege acquisition.
- [x] Reuse the existing transport reconnection mechanism.
- [x] Preserve the existing forwarder package and locked dependencies.

##### Automated Validation

- [x] Implement isolated TAP readiness regression tests.
- [x] Validate all 27 TAP readiness checks.
- [x] Implement managed guest service evaluation tests.
- [x] Validate all 36 managed guest service checks.
- [x] Revalidate all 30 guest network evaluation checks.
- [x] Revalidate all 22 guest forwarder CLI checks.
- [x] Validate the combined 115-check regression baseline.
- [x] Validate cross-architecture flake evaluation.
- [x] Validate Nix formatting and GitHub Actions workflow syntax.
- [x] Integrate both new checks into the existing CI workflow.
- [x] Verify unchanged guest forwarder package and patch.
- [x] Verify unchanged flake lock.
- [ ] Validate remote CI execution for the Stage 10.2 implementation.

| Automated check | Passed | Total |
| --- | --- | --- |
| Guest network evaluation | 30 | 30 |
| Guest forwarder CLI | 22 | 22 |
| TAP readiness | 27 | 27 |
| Managed guest service evaluation | 36 | 36 |
| Total | 115 | 115 |

Native check execution was validated on x86_64-linux.
Native aarch64-linux execution remains unvalidated.

##### Downstream Integration and Deployment

- [ ] Integrate the managed service into the developer platform.
- [ ] Preserve the existing declarative network and proxy configuration.
- [ ] Evaluate the updated downstream NixOS configuration.
- [ ] Build a signed incremental offline system update.
- [ ] Validate update authenticity and dependency integrity.
- [ ] Deploy the updated system into the existing Hyper-V guest.

##### Runtime Acceptance

- [ ] Validate real kernel TAP readiness attributes.
- [ ] Validate managed service execution with restricted capabilities.
- [ ] Validate automatic managed forwarder startup.
- [ ] Validate startup timeout and termination behavior.
- [ ] Validate prevention of competing TAP attachments.
- [ ] Validate persistent TAP retention during service shutdown.
- [ ] Validate recovery after host process restart.
- [ ] Validate recovery after guest transport interruption.
- [ ] Validate recovery after operating system restarts.
- [ ] Validate guest startup while the host connector is unavailable.
- [ ] Validate recovery when the host connector becomes available.
- [ ] Validate unexpected guest forwarder process termination.
- [ ] Validate native DHCP, routing, and DNS cleanup and recovery.
- [ ] Validate authentication proxy continuity during managed
      transport recovery.
- [ ] Validate the hardened guest forwarder executable under Hyper-V.
- [ ] Evaluate and establish bounded automatic reconnection,
      including potentially blocked transport operations.
- [ ] Investigate the observed initial zero-value VM identifier
      without relaxing host authorization.

The readiness helper validates interface properties before
process startup but does not guarantee their continued
availability during internal transport reconnect attempts.

Manual and managed forwarder operation must not run
concurrently on the same TAP interface.

Process restart delays are bounded and configurable.
Recovery from indefinitely blocked transport operations
is not currently guaranteed.

Successful automated validation does not establish
completed runtime acceptance or production readiness.

See [Technology Evaluation](evaluation.md) for detailed
implementation results and acceptance boundaries.

#### Stage 10.3 – Declarative Proxy Integration

Status: partially validated during Stage 10.1.

The downstream developer platform provides the proxy
configuration. Authentication credentials and proxy-specific
configuration remain outside hyperv-connect.

- [x] Integrate an existing authorized authentication proxy.
- [x] Configure the system-wide proxy environment.
- [x] Configure local proxy exclusions.
- [x] Configure the Nix daemon proxy environment.
- [x] Validate effective service proxy configuration.
- [x] Validate proxy startup without an established transport.
- [x] Validate proxy continuity across transport interruption.
- [x] Validate Nix binary cache substitution without temporary
      proxy configuration.
- [ ] Finalize proxy readiness integration with the managed
      guest forwarder service.
- [x] Preserve existing authentication and secret management.
- [x] Validate application connectivity after system reboot.

Proxy integration must preserve existing organizational
network and authentication policies.

Authentication credentials must remain outside
hyperv-connect.

#### Stage 10.4 – Developer Platform Integration

Status: partially validated during Stage 10.1.

- [x] Enable required Nix experimental features declaratively.
- [x] Support Nix command and flake-based workflows.
- [x] Validate binary cache substitution after system provisioning.
- [x] Validate execution of a newly downloaded Nix package.
- [ ] Preserve local build capability.
- [ ] Support repository-pinned development toolchains.
- [ ] Validate reproducible development environments.
- [ ] Validate Git and Go workflows after system provisioning.
- [ ] Evaluate declarative container tooling integration.
- [ ] Define an explicit container image trust policy.
- [ ] Evaluate Docker daemon proxy configuration.
- [ ] Validate container runtime networking separately.

Do not globally disable local Nix builds.

Do not adopt temporary application acceptance trust policies
as production security defaults.

#### Stage 10.5 – Host Lifecycle Integration

- [ ] Define the supported Windows host startup model.
- [ ] Evaluate non-administrative operation requirements.
- [ ] Validate host wrapper shutdown during an active
      VM connection.
- [ ] Validate scripted startup after operating system reboots.
- [ ] Validate startup timeout and forced termination paths.
- [ ] Evaluate Windows service integration where appropriate.
- [ ] Preserve existing host security and network controls.

#### Stage 10.6 – Platform Acceptance

- [ ] Validate declarative deployment into a clean guest.
- [ ] Validate independent workstation enrollment.
- [ ] Validate rollback to a previous system generation.
- [ ] Investigate external DNS resolution in the evaluated
      guest environment.
- [ ] Validate managed service startup.
- [ ] Validate network and proxy readiness.
- [ ] Validate automatic connection recovery.
- [ ] Validate developer application workflows.
- [ ] Validate controlled shutdown and restart.
- [ ] Record platform compatibility results and limitations.
- [ ] Document deployment and troubleshooting procedures.

Introduce networking implementation changes only when
supported by a demonstrated integration or compatibility gap.

### Planned Milestones

| Stage | Objective |
| --- | --- |
| 10 | Declarative platform and lifecycle integration |
| 11 | Extended networking and operational validation |
| 12 | Productization and release preparation |

These milestones define the current development priorities.

The detailed phase checklist below remains the authoritative
backlog of technical requirements and evaluation tasks.

Milestone ordering may change when platform acceptance
identifies a prerequisite or architectural limitation.

### Dependency Maintenance

- [ ] Resolve DHCP module vulnerability GO-2026-6237.
  - No reachable vulnerable call path was identified
    during the Stage 8 vulnerability assessment.
  - Evaluate the corrected dependency version.
  - Re-run affected DHCP and networking acceptance checks.
- [x] Align the canonical guest forwarder build with the
  pinned Go security toolchain.
  - Public package and NixOS module derivations match.
  - Go 1.26.11 verified in the built executable.
  - Binary vulnerability assessment reported no findings.
  - All 120 automated Nix integration checks passed locally.
  - Package override compatibility validated.
- [ ] Validate the corrected guest package in the
  downstream developer platform and real Hyper-V runtime.
- [ ] Remove the temporary `nixpkgs-go` input when the
  stable Nixpkgs branch provides an appropriate patched
  Go toolchain.
  - Preserve reproducible toolchain configuration.
  - Revalidate builds and applicable regression checks.

### Architecture Consolidation

The canonical guest package architecture is documented
in [ADR 0007](adr/0007-canonical-guest-package-toolchain.md).

The next DNS integration milestone must support
host-managed and guest-managed resolution as equally
supported operating modes.

Required capabilities include:

- [ ] Declarative DNS mode selection.
- [ ] Configurable DHCP DNS adoption.
- [ ] Explicit guest-side DNS server configuration.
- [ ] Authorized DNS transport and destination policy enforcement.
- [ ] Preservation of native host resolver integration.
- [ ] Positive and negative DNS acceptance scenarios.
- [ ] Downstream enterprise application compatibility.

Multi-workstation integration must additionally establish
appropriate per-machine network identity configuration.

### Resume Development

1. Read `AGENTS.md` and this roadmap.
2. Review the relevant requirements and architecture.
3. Review the latest compatibility baseline.
4. Verify the current branch and working tree state.
5. Continue with the first incomplete active milestone task.

Do not repeat completed experiments without a documented
technical reason.

Preserve historical validation evidence and record new
results separately when the tested implementation changes.

## Phase 1 – Project Foundation

- [x] Repository and licensing
- [x] Reproducible development environment
- [x] Project documentation
- [x] CI and quality gates
- [x] Repository protection

## Phase 2 – Technology Evaluation

- [ ] Review native Hyper-V networking
  - [x] Validate native Hyper-V socket transport
  - [x] Validate positive VM identity checks
  - [x] Validate rejection of unauthorized VMs
  - [ ] Complete native networking comparison
- [ ] Evaluate gvisor-tap-vsock
  - [x] Review upstream implementation
  - [x] Validate unmodified Linux gvforwarder
  - [x] Validate native TAP and Ethernet transport
  - [x] Validate isolated virtual networking
  - [x] Validate TCP, UDP, ICMP, and DNS
  - [x] Validate native system resolver integration
  - [x] Identify and resolve TAP persistence limitation
  - [x] Package patched gvforwarder with Nix
  - [x] Validate Nix-built gvforwarder under Hyper-V
  - [x] Submit TAP persistence patch upstream
  - [x] Address empty interface name review finding
  - [x] Address interface name allocation template review finding
  - [x] Address overlong interface name truncation review finding
  - [x] Publish all three upstream review corrections with DCO sign-off
  - [x] Synchronize review corrections into the local v0.9.1 patch
  - [x] Validate exact patch application and Nix package construction
  - [ ] Complete upstream review and acceptance
  - [ ] Adopt upstream release containing TAP persistence fix
  - [ ] Evaluate upstream integration alternatives
- [x] Review wsl-vpnkit
- [ ] Validate promising approaches
  - [x] Validate destination-based TCP policy
  - [x] Validate TCP policy audit mode
  - [x] Validate isolated TCP policy enforcement
  - [x] Validate bidirectional TCP payload transfer
  - [x] Validate internal service regression tests
  - [x] Evaluate host-side TCP relay in an authorized environment
    - [x] Validate isolated native host-side TCP relay
    - [x] Integrate streaming relay into the gVisor data path
    - [x] Validate end-to-end payload integrity up to 8 MiB
    - [x] Validate policy and internal service regressions
    - [x] Evaluate authorized external TCP connectivity
  - [ ] Validate host and organizational policy compliance
  - [ ] Evaluate external DNS and UDP requirements
    - [x] Integrate native host address resolution
    - [x] Validate external IPv4 address resolution
    - [x] Validate native host resolution over guest DNS UDP and TCP
    - [x] Validate DNS response truncation and EDNS0 handling
    - [x] Validate DNS lookup cancellation and concurrency limits
    - [ ] Investigate external address resolution in the evaluated
          declarative guest environment
    - [ ] Validate positive AAAA resolution in a real host environment
    - [ ] Evaluate broader DNS record and protocol support
    - [ ] Integrate external UDP forwarding
    - [ ] Validate external UDP forwarding
    - [ ] Validate QUIC and HTTP/3 compatibility
  - [x] Evaluate persistent guest network configuration
    - [x] Retain TAP configuration across transport loss
    - [x] Validate declarative configuration across guest reboots
    - [x] Validate DHCP and route cleanup after carrier loss
    - [x] Validate network configuration recovery after manual
          forwarder restart
  - [ ] Evaluate connection lifecycle and resource limits
    - [x] Implement independent session management
    - [x] Validate concurrent session capacity
    - [x] Validate session timeout and slot reuse
    - [x] Validate echo payload processing limit
    - [x] Validate bounded graceful TCP shutdown
    - [ ] Evaluate production connection lifecycle and resource limits
    - [ ] Evaluate endpoint creation cancellation
      - [x] Identify upstream handshake cancellation limitation
      - [ ] Evaluate context-aware endpoint creation
      - [ ] Validate cancellation during pending TCP handshakes
    - [ ] Propagate VM disconnection into session contexts
      - [x] Implement independent runtime lifecycle
      - [x] Derive TCP session contexts from runtime context
      - [x] Validate cancellation of an established TCP relay session
      - [x] Validate controlled runtime shutdown
      - [x] Validate independent runtime reconnection
      - [x] Validate cancellation of multiple active sessions
      - [x] Validate cancellation of eight concurrent gVisor relay sessions
      - [x] Validate complete runtime handler release
      - [x] Identify asynchronous forwarder admission limitation
      - [ ] Synchronize late-starting forwarder handlers
      - [ ] Validate runtime shutdown failure handling
        - [x] Implement ordered shutdown coordinator
        - [x] Validate shutdown step failure propagation
        - [x] Validate blocked shutdown operation handling
        - [x] Validate shutdown deadline enforcement
        - [x] Validate integrated successful shutdown
        - [ ] Propagate internal service shutdown errors
        - [ ] Validate fatal host exit after incomplete cleanup
    - [ ] Evaluate controlled host process shutdown
      - [x] Implement process-derived runtime contexts
      - [x] Implement listener cancellation
      - [x] Implement transport cancellation
      - [x] Synchronize listener and transport cancellation callbacks
      - [x] Validate Ctrl+C during active relay sessions
      - [x] Validate Ctrl+C while waiting for VM connections
      - [x] Verify successful process exit codes
      - [ ] Evaluate Windows Service Control integration
      - [ ] Evaluate operating system shutdown handling
      - [ ] Validate bounded cancellation callback completion
    - [ ] Improve session termination logging
      - [x] Record relay transfer counters and termination errors
      - [x] Record context cancellation errors
      - [x] Record individual runtime shutdown step durations
      - [x] Record total runtime shutdown duration
      - [x] Record remaining runtime handler count
      - [ ] Distinguish expected transport closure from unexpected failures
      - [ ] Evaluate production logging and observability requirements
    - [x] Validate native TCP transport primitives
    - [x] Validate buffered loopback relay
    - [x] Validate incremental TCP stream processing
    - [x] Validate integrated full-duplex relay streaming
    - [ ] Validate integrated relay cancellation
      - [x] Validate context cancellation in native loopback tests
      - [x] Validate connection cleanup and session capacity recovery
      - [x] Validate cancellation of an established gVisor relay session
      - [x] Validate relay component cancellation during blocked writes
      - [x] Validate relay component cancellation during blocked reads
      - [x] Validate relay component deadline expiration
      - [x] Validate relay component transfer failure handling
      - [x] Validate relay component half-close failure handling
      - [x] Validate relay component handling of already canceled contexts
      - [x] Validate exactly-once relay-owned connection closure
      - [x] Validate concurrent runtime cancellation in component integration tests
      - [x] Validate concurrent integrated relay session cancellation
      - [ ] Validate cancellation during blocked gVisor writes
    - [x] Automate native streaming relay acceptance tests
    - [ ] Complete automated Hyper-V data-path validation
    - [ ] Validate concurrent integrated relay sessions under load
      - [x] Validate eight simultaneous integrated TCP relay sessions
      - [x] Validate rejection of an additional session at capacity
      - [x] Validate bidirectional payload transfer across concurrent sessions
      - [x] Validate concurrent session cancellation and runtime recovery
      - [ ] Validate sustained concurrent streaming under load
    - [ ] Validate relay deadline and transfer failure handling
      - [x] Validate component-level context deadline expiration
      - [x] Validate component-level transfer failure propagation
      - [x] Validate component-level half-close failure handling
      - [x] Validate integrated TCP session timeout
      - [ ] Validate integrated relay transfer failure handling
      - [ ] Validate integrated relay deadline behavior under load
    - [ ] Evaluate sustained throughput and resource consumption
      - [x] Implement runtime shutdown duration instrumentation
      - [x] Record shutdown duration with eight active relay sessions
      - [x] Record shutdown duration following host process cancellation
      - [ ] Benchmark runtime initialization and shutdown performance
      - [ ] Benchmark sustained bidirectional throughput
      - [ ] Benchmark concurrent streaming throughput
      - [ ] Evaluate CPU and memory consumption
      - [ ] Evaluate resource consumption across repeated runtime reconnections
  - [ ] Evaluate automatic reconnection
    - [x] Validate recovery after host process restart
    - [x] Validate recovery after guest transport disconnection
    - [x] Validate reconnection after active session cancellation
    - [x] Validate recovery after concurrent session cancellation
    - [ ] Validate recovery after operating system restarts
    - [ ] Validate recovery after network and VPN changes
  - [ ] Evaluate multi-VM isolation
  - [ ] Evaluate Docker and development tool compatibility
  - [ ] Evaluate administrative requirements
  - [ ] Compare implementation complexity and dependencies
- [ ] Evaluate declarative networking configuration
  - [x] Implement named network policy profiles
  - [x] Implement declarative VM-to-policy assignments
  - [x] Validate configuration and VM identifiers
  - [x] Validate IPv4 CIDR and TCP/UDP port rules
  - [x] Validate default-deny and deny precedence
  - [x] Configure native DNS resolution per network profile
  - [x] Validate automatic guest IPv4 configuration using DHCP
  - [x] Validate declarative guest configuration across reboots
  - [ ] Evaluate configuration reload and lifecycle integration
- [ ] Establish a reusable compatibility regression baseline
  - [x] Automate Linux package regression tests
  - [x] Automate Windows host integration tests
  - [x] Validate the integrated Ethernet gateway data path
  - [x] Implement GitHub Actions regression workflow
  - [x] Validate GitHub Actions execution
  - [x] Implement reusable host and guest acceptance scripts
  - [x] Generate machine-readable acceptance reports
  - [x] Validate external TCP connectivity and policy enforcement
  - [x] Validate transport interruption and recovery
  - [x] Validate controlled host shutdown
  - [x] Record the validated operating systems and dependencies
  - [x] Capture exact guest forwarder build identity
    - The Stage 10.1 Nix-built executable matched the previously
      validated binary.
  - [x] Record the hardened guest forwarder executable identity
  - [x] Implement reusable guest forwarder CLI regression checks
  - [x] Validate all 22 CLI checks on x86_64-linux
  - [x] Validate 15-byte ASCII and UTF-8 startup boundary cases
  - [x] Validate startup compatibility without TAP persistence
  - [x] Revalidate all 30 guest network evaluation checks
  - [x] Validate cross-architecture flake evaluation
  - [x] Integrate CLI regression checks into Nix integration CI
  - [ ] Validate remote execution of the expanded Nix integration CI
  - [ ] Validate native aarch64-linux CLI check execution
  - [ ] Validate the hardened executable under Hyper-V during Stage 10.2
  - [x] Validate signed incremental offline integration deployment
  - [x] Validate declarative guest networking lifecycle
  - [ ] Extend acceptance coverage to concurrent multi-VM operation
  - [ ] Extend acceptance coverage to external UDP and IPv6
- [ ] Validate application compatibility
  - [x] Validate application-specific proxy connectivity
  - [x] Validate HTTP application connectivity
  - [x] Validate HTTPS application connectivity
  - [x] Validate Git repository access and cloning
  - [x] Validate Go module retrieval and integrity verification
  - [x] Validate reproducible Nix development environments
  - [x] Validate Nix binary cache and package provisioning
  - [x] Validate container registry connectivity
  - [x] Validate OCI image retrieval and local inspection
  - [ ] Validate Docker daemon connectivity
  - [ ] Validate running container network connectivity
  - [ ] Automate application compatibility regression tests
- [ ] Select the simplest viable architecture
- [ ] Record the architecture decision in an ADR

## Phase 3 – Core Connectivity

- [ ] Transparent guest networking
- [ ] Host and guest service integration
- [ ] Automatic connection recovery
- [ ] Multi-VM support
- [ ] Application compatibility tests

## Phase 4 – Optional Integration

- [ ] Host-guest file sharing
- [ ] Artifact transfer
- [ ] Proxy integration
- [ ] Declarative NixOS integration

## Phase 5 – Stable Release

- [ ] Installation and configuration
- [ ] Security review
- [ ] Integration testing
- [ ] Automated release pipeline
- [ ] User documentation

The implementation scope and release milestones depend
on the technology evaluation results.
