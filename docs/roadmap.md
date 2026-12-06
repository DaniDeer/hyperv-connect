# Roadmap

## Current Development Status

### Completed Milestone

Stage 9 – Real-World Application Compatibility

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

### Previous Milestone

Stage 8 – Declarative Hyper-V Networking Evaluation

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
- [ ] Validate Nix integration CI execution.
- [ ] Validate declarative deployment into a real Hyper-V guest.
- [ ] Validate runtime TAP creation and interface properties.
- [ ] Validate native DHCP, routes, and DNS integration.
- [ ] Validate configuration persistence across guest reboots.
- [ ] Preserve compatibility with offline system provisioning.

#### Stage 10.2 – Managed Guest Lifecycle

- [ ] Implement a managed guest forwarder systemd service.
- [ ] Define service startup and shutdown dependencies.
- [ ] Integrate network readiness detection.
- [ ] Implement bounded automatic reconnection.
- [ ] Validate recovery after host process restart.
- [ ] Validate recovery after guest transport interruption.
- [ ] Validate recovery after operating system restarts.
- [ ] Validate startup timeout and termination behavior.

#### Stage 10.3 – Declarative Proxy Integration

- [ ] Integrate an existing authorized authentication proxy.
- [ ] Configure the system-wide proxy environment.
- [ ] Configure local proxy exclusions.
- [ ] Configure the Nix daemon proxy environment.
- [ ] Validate effective service proxy configuration.
- [ ] Define proxy service dependencies and readiness.
- [ ] Preserve existing authentication and secret management.
- [ ] Validate application connectivity after system reboot.

Proxy integration must preserve existing organizational
network and authentication policies.

Authentication credentials must remain outside
hyperv-connect.

#### Stage 10.4 – Developer Platform Integration

- [ ] Enable required Nix experimental features declaratively.
- [ ] Support Nix command and flake-based workflows.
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
- [ ] Remove the temporary `nixpkgs-go` input when the
  stable Nixpkgs branch provides an appropriate patched
  Go toolchain.
  - Preserve reproducible toolchain configuration.
  - Revalidate builds and applicable regression checks.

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
  - [ ] Track upstream review and acceptance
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
    - [ ] Validate positive AAAA resolution in a real host environment
    - [ ] Evaluate broader DNS record and protocol support
    - [ ] Integrate external UDP forwarding
    - [ ] Validate external UDP forwarding
    - [ ] Validate QUIC and HTTP/3 compatibility
  - [ ] Evaluate persistent guest network configuration
    - [x] Retain TAP configuration across transport loss
    - [ ] Validate declarative configuration across guest reboots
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
  - [ ] Validate declarative guest configuration across reboots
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
  - [ ] Capture exact guest forwarder build identity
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
