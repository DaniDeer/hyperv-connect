# Roadmap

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
  - [ ] Evaluate host-side TCP relay in an authorized environment
    - [x] Validate isolated native host-side TCP relay
    - [x] Integrate streaming relay into the gVisor data path
    - [x] Validate end-to-end payload integrity up to 8 MiB
    - [x] Validate policy and internal service regressions
    - [ ] Evaluate authorized external TCP connectivity
  - [ ] Validate host and organizational policy compliance
  - [ ] Evaluate external DNS and UDP requirements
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
    - [ ] Propagate VM disconnection into session contexts
      - [x] Implement independent runtime lifecycle
      - [x] Derive TCP session contexts from runtime context
      - [x] Validate cancellation of an established TCP relay session
      - [x] Validate controlled runtime shutdown
      - [x] Validate independent runtime reconnection
      - [ ] Validate cancellation of multiple active sessions
      - [ ] Synchronize late-starting forwarder handlers
      - [ ] Validate runtime shutdown failure handling
    - [ ] Improve session termination logging
    - [x] Validate native TCP transport primitives
    - [x] Validate buffered loopback relay
    - [x] Validate incremental TCP stream processing
    - [x] Validate integrated full-duplex relay streaming
    - [ ] Validate integrated relay cancellation
      - [x] Validate context cancellation in native loopback tests
      - [x] Validate connection cleanup and session capacity recovery
      - [ ] Validate cancellation during blocked writes
      - [x] Validate cancellation of an established gVisor relay session
    - [x] Automate native streaming relay acceptance tests
    - [ ] Automate integrated Hyper-V data-path tests
    - [ ] Validate concurrent integrated relay sessions under load
    - [ ] Validate relay deadline and transfer failure handling
    - [ ] Evaluate sustained throughput and resource consumption
  - [ ] Evaluate automatic reconnection
    - [x] Validate recovery after host process restart
    - [x] Validate recovery after guest transport disconnection
    - [x] Validate reconnection after active session cancellation
    - [ ] Validate recovery after operating system restarts
    - [ ] Validate recovery after network and VPN changes
  - [ ] Evaluate multi-VM isolation
  - [ ] Evaluate Docker and development tool compatibility
  - [ ] Evaluate administrative requirements
  - [ ] Compare implementation complexity and dependencies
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
