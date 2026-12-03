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
    - [ ] Automate integrated Hyper-V data-path tests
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
