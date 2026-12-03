# Technology Evaluation

## Objective

Identify the simplest architecture that provides transparent
network connectivity for Hyper-V Linux guests.

## Candidates

| Candidate | Approach | Status |
| --- | --- | --- |
| Native Hyper-V networking | Windows networking and NAT | Evaluation ongoing |
| gvisor-tap-vsock | Go-based userspace networking | Partially validated |
| wsl-vpnkit | WSL-specific integration reference | Reviewed |
| Custom Go connector | Integration of existing components | Experimental validation ongoing |

### References

- [Hyper-V NAT networking](https://learn.microsoft.com/en-us/virtualization/hyper-v-on-windows/user-guide/setup-nat-network)
- [gvisor-tap-vsock](https://github.com/containers/gvisor-tap-vsock)
- [wsl-vpnkit](https://github.com/sakai135/wsl-vpnkit)
- [VPNKit](https://github.com/moby/vpnkit)

## Evaluation Criteria

- Application transparency.
- TCP, UDP, and DNS support.
- Implementation complexity and dependencies.
- Native Hyper-V compatibility.
- Wi-Fi, Ethernet, and VPN compatibility.
- Multi-VM support and isolation.
- Administrative requirements.
- Security and policy compliance.
- Recovery and maintainability.
- Upstream licensing and maintenance.

## Evaluation Process

1. Review existing implementations and documentation.
2. Identify reusable components and limitations.
3. Validate promising candidates in an authorized test environment.
4. Compare results against the evaluation criteria.
5. Select the simplest viable architecture.

## Results

### gvisor-tap-vsock

Source revision: `3711fba6d1383bfb3be5d600ae17ea9cd3ffd31b`

Source review confirms:

- Go-based userspace networking.
- Native Windows Hyper-V socket support.
- Linux vsock transport.
- Configurable networking, DNS, DHCP, and port forwarding.
- YAML configuration and network diagnostics.
- Optional authentication for guest-facing forwarding APIs.

Open questions:

- VM-specific authentication and authorization.
- Management and data-plane security boundaries.
- Multi-VM isolation.
- Service lifecycle integration.
- Practical application compatibility.
- Host network policy enforcement.

Existing components should be preferred over a custom
network stack.

### wsl-vpnkit

Source revision: `d51457221166a687d807edcdb02b9fc93c4aeb33`

The project reuses gvisor-tap-vsock binaries and provides
configuration, lifecycle management, and network integration.

Its stdio transport relies on WSL interoperability and
cannot be directly transferred to regular Hyper-V guests.

The integration approach is a useful reference.

### Native Hyper-V Socket Transport

Status: Validated on 2026-12-03.

A standalone Go experiment demonstrated bidirectional communication
between a Windows Hyper-V host and a NixOS guest.

Results:

- Native Hyper-V socket communication.
- Positive VM identity validation.
- No virtual Ethernet connection required.
- No WSL dependency.
- No firewall, VPN configuration, or routing changes.

The transport is suitable for further networking evaluation.

Negative authorization was subsequently validated in the
controlled connectivity experiment.

Multi-VM isolation remains pending.

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/main/experiments/hvsock-transport/README.md)

### Native TAP Networking

Status: Validated on 2026-12-03.

An unmodified gvforwarder v0.9.1 connected a native Linux TAP
interface to an isolated Windows test endpoint.

Results:

- Native Linux network interface.
- Bidirectional Ethernet frame transport over Hyper-V sockets.
- Successful ARP resolution and native Linux routing.
- Successful ICMP communication without application changes.
- Zero packet loss across four ICMP echo requests.
- Average round-trip time of 0.819 ms.

No firewall, VPN configuration, or host routing changes were required.

TCP, UDP, DNS, external connectivity, and multi-VM isolation
remain pending.

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/main/experiments/tap-networking/README.md)

### Virtual Networking

Status: Validated on 2026-12-03.

Existing gvisor-tap-vsock and gVisor components were successfully
integrated into an isolated virtual network.

Results:

- Native Linux TAP interface with unmodified gvforwarder.
- Successful ARP, IPv4, ICMP, TCP, and UDP communication.
- Successful DNS resolution over UDP and TCP.
- Native system resolver integration.
- Transparent HTTP access using a hostname.
- No application-specific connector configuration.
- No external network or DNS forwarding.

The experiment confirms that existing networking components
can be selectively integrated without implementing a custom
network stack.

Automatic reconnection was subsequently validated in the
controlled connectivity experiment.

External connectivity, host network policy enforcement,
Docker compatibility, and multi-VM isolation remain pending.

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/main/experiments/virtual-networking/README.md)

### Controlled Connectivity

Status: Partially validated on 2026-12-03.

The experiment extends isolated virtual networking with
explicit destination-based TCP policy decisions.

It reuses the existing Hyper-V socket transport,
gvforwarder, and gVisor network stack.

#### Stage 1 – TCP policy auditing

Results:

- Exact IPv4 address and TCP port matching.
- Default-deny behavior.
- Validation of policy configuration.
- Rejection of unsupported destination addresses.
- Explicit ALLOW and DENY audit logging.
- No external network connections.

All six manual acceptance tests passed.

Reference commit: `ce834a2`.

#### Stage 2 – Isolated TCP policy enforcement

Results:

- Audit mode remains the default.
- Local TCP test mode requires explicit activation.
- Policy evaluation occurs before TCP endpoint creation.
- Successful TCP connection establishment for an allowed
  destination.
- Successful bidirectional TCP payload transfer.
- TCP reset for non-allowed destinations.
- Default-deny behavior with an empty allowlist.
- Successful HTTP, UDP, and DNS regression tests.
- Successful internal DNS resolution over UDP and TCP.

All nine manual acceptance tests passed.

Reference commit: `a548029`.

Automated policy tests passed with the Go race detector.
Windows AMD64 cross-compilation succeeded.

#### Stage 3a – Session lifecycle and resource management

Validated on 2026-12-03.

Results:

- Independent session manager without additional dependencies.
- Maximum of eight reserved TCP test sessions.
- Rejection of a ninth concurrent connection.
- Termination of established idle sessions after ten seconds.
- Successful session slot reuse after termination.
- Enforcement of a 64 KiB echo processing limit.
- Successful audit-mode regression.
- Automated policy and session tests with the race detector.

The payload boundary tests demonstrated complete echo
delivery for 32 KiB and 64 KiB inputs.

For a 128 KiB input, the host processed 64 KiB while the
guest received only 24420 bytes. Graceful shutdown under
excess input remains an open evaluation point.

Cancellation during endpoint creation, VM disconnection
propagation, termination reason logging, and integrated
data-path tests remain pending.

The resource limits apply to the isolated TCP test handler.
No external forwarding has been introduced.

#### Stage 3b – Bounded graceful TCP shutdown

Validated on 2026-12-03.

Native TCP half-close and bounded graceful shutdown
were validated through automated tests.

The isolated gVisor echo handler was subsequently
updated and validated in the Hyper-V test environment.

Results:

- Complete echo delivery for 32 KiB and 64 KiB inputs.
- Complete delivery of the permitted 64 KiB echo
  for a 128 KiB input.
- Previous incomplete delivery of 24420 bytes
  resolved for the tested 128 KiB case.
- Existing session capacity and deadlines preserved.
- Successful policy, HTTP, UDP, and DNS regressions.

Graceful shutdown uses a bounded drain operation
and remains subject to the overall session deadline.

The configured limits are experimental and must not
be interpreted as production networking requirements.

Arbitrary excess input and clients without half-close
remain lifecycle considerations.

External forwarding remains disabled.

#### Stage 3c – Native TCP transport evaluation

Validated on 2026-12-03 using isolated loopback tests.

Native TCP supports concurrent bidirectional transfer,
half-close, and cancellation through connection closure.

Byte-exact delivery of 1 MiB in each direction was
confirmed with the Go race detector enabled.

These results establish native TCP transport capabilities.

Subsequent isolated loopback tests validated:

- Independent transport lifecycle and session cleanup.
- Buffered request and response relay between TCP connections.
- Byte-exact delivery of 1 MiB requests and responses.
- TCP half-close propagation.
- Incremental processing of an 8 MiB data stream.
- Fixed 32 KiB application-level processing buffer.

Integrated full-duplex relay streaming and host-side relay
integration were subsequently validated in Stage 5.

Cancellation under blocked relay load remains pending.

External forwarding remains disabled.

#### Stage 4a – Negative VM authorization

Validated on 2026-12-03.

The host rejected five connection attempts when configured
with a VM identity different from the connecting guest.

Restoring the authorized VM identity restored the Ethernet
transport and internal HTTP connectivity.

This validates identity-based connection rejection for the
tested VM. Concurrent multi-VM isolation remains unvalidated.

#### Stage 4b – Automatic reconnection and TAP persistence

Validated on 2026-12-03.

The original gvforwarder v0.9.1 automatically reconnected
after a host process restart but cleared TAP persistence.

Closing the TAP descriptor removed the interface and its
network configuration, requiring manual recovery.

A minimal upstream patch introduces an optional `-persist`
flag while preserving the original default behavior.

Results:

- Persistent TAP interface retained during transport loss.
- IPv4 configuration retained during transport loss.
- Automatic VM reauthorization and transport reconnection.
- Automatic restoration of internal HTTP connectivity.
- No guest connector restart or manual reconfiguration.
- Successful Nix package build from hash-pinned sources.
- Successful runtime acceptance of the Nix-built binary.

The patched connector was validated using both a manual
Go build and the Nix package.

The result establishes automatic recovery after a host
process restart in the isolated test environment.

Operating system restarts, declarative guest configuration,
network changes, and production service integration remain
pending.

External forwarding remains disabled.

#### Stage 5 – Integrated bidirectional TCP streaming relay

Validated on 2026-12-03.

A reusable bidirectional streaming relay was implemented
using the Go standard library.

The relay uses a connection interface supporting native
TCP connections and gVisor TCP connections.

The existing destination policy and independent session
manager were retained.

Automated native loopback validation demonstrated:

- Simultaneous bidirectional transfers of 8 MiB per direction.
- Incremental delivery before sender completion.
- Fixed 32 KiB copy buffers per transfer direction.
- SHA256 payload integrity.
- TCP half-close propagation.
- Context-based cancellation.
- Connection cleanup before session release.
- Successful session capacity recovery.

All internal package tests passed with the Go race detector.

Reference commit for the native streaming relay: `a93cbfa`.

The relay was subsequently integrated into the existing
gVisor TCP data path and validated under Hyper-V.

The integrated data path connects a native Linux application
through the existing TAP interface, Hyper-V socket transport,
gVisor TCP endpoint, and streaming relay to a dedicated
native Windows TCP loopback test service.

Runtime acceptance results:

| Test | Result |
| --- | --- |
| Initial integrated TCP transfer | PASS |
| 32 KiB payload integrity | PASS |
| 64 KiB payload integrity | PASS |
| 128 KiB payload integrity | PASS |
| 1 MiB payload integrity | PASS |
| 8 MiB payload integrity | PASS |
| Default-deny policy | PASS |
| HTTP service regression | PASS |
| UDP service regression | PASS |
| DNS over UDP regression | PASS |
| DNS over TCP regression | PASS |
| Relay session recovery | PASS |

All twelve runtime acceptance tests passed.

The five payload validation sessions returned byte-identical
data and terminated without errors.

Host-side transfer counters matched the transmitted and
received payload sizes.

The maximum validated payload of 8 MiB exceeds the previous
bounded echo processing limit by a factor of 128.

The relay uses 64 KiB of explicit copy buffers per session,
independent of the transferred payload size.

The existing eight-session capacity and ten-second session
deadline were retained.

Automatic guest transport reconnection was confirmed
without restarting the guest connector.

The experiment retains the existing audit mode and bounded
echo mode. The local streaming relay mode requires explicit
activation.

The native test service binds exclusively to an automatically
allocated IPv4 loopback port.

The local relay mode accepts only the virtual destination
`192.168.127.1:9443`, subject to the existing destination
policy.

The guest cannot select the native connection target.

The Windows AMD64 host build succeeded, and binary integrity
was verified using SHA256 after transfer to the host.

These results validate the feasibility of integrating a
native host-side TCP relay with the existing gVisor network
stack without implementing a custom network stack.

External forwarding remains disabled.

#### Stage 6 – VM network runtime lifecycle

Validated on 2026-12-03.

The host networking implementation was restructured to
associate an independent network runtime with each
authorized VM transport connection.

Each runtime owns its network stack, TAP switch, internal
services, session manager, and transport context.

TCP sessions derive their contexts from the runtime context.

An independent lifecycle package coordinates handler
admission, cancellation, and resource cleanup.

Automated validation demonstrated:

- Runtime context cancellation propagation.
- Admission rejection during shutdown.
- Explicit handler release before shutdown completion.
- Concurrent handler admission and shutdown.
- Independent runtime state after reconnection.
- Parent context cancellation.

All internal package tests passed with the Go race detector.

The Windows AMD64 host build completed successfully.

Runtime validation covered three consecutive authorized
VM transport connections within the same host process.

Results:

- Successful runtime and internal service initialization.
- Existing ten-second TCP session timeout retained.
- Controlled shutdown without active TCP handlers.
- Independent network runtime initialization after reconnect.
- Persistent guest TAP configuration retained.
- HTTP and TCP relay connectivity restored.
- Cancellation of an active TCP relay session following
  VM transport disconnection.
- Successful handler and registered service worker cleanup.
- Successful gVisor stack destruction.
- Successful reconnection following active session cancellation.
- No Windows host process restart required.

The active relay session was canceled approximately three
seconds after establishment, before the existing ten-second
session deadline.

The runtime reported one active handler at shutdown and
the relay reported context cancellation.

All shutdown completion messages were recorded within the
same second as the transport disconnection.

The subsequent runtime successfully processed a new TCP
relay session without inheriting the previous runtime's
active session state.

The experimental runtime shutdown budget is 15 seconds.

A failed shutdown prevents the host from accepting another
transport connection by terminating the host process.

The results establish controlled runtime recovery for the
tested established TCP relay session.

Cancellation of multiple simultaneous sessions, blocked
endpoint creation, late-starting forwarder handlers, blocked
writes, and explicit shutdown failure handling remain open
evaluation points.

External forwarding remains disabled.

#### Stage 7 – Runtime lifecycle hardening

Validated on 2026-12-03.

The existing runtime lifecycle was extended with
synchronized relay connection closure, concurrent session
cancellation tests, an ordered shutdown coordinator, and
controlled host process termination.

Automated validation covered:

- Cancellation during blocked relay reads and writes.
- Context deadline expiration.
- Transfer and half-close failure handling.
- Exactly-once relay-owned connection closure.
- Concurrent cancellation of eight relay sessions.
- Session capacity enforcement and complete release.
- Independent runtime admission.
- Ordered shutdown execution.
- Shutdown error propagation.
- Blocked cleanup operation handling.
- Shutdown deadline enforcement.

The six relay termination tests passed 20 repeated runs.

The concurrent runtime cancellation test passed 50
repeated runs.

The five shutdown coordinator tests passed 20 repeated runs.

All tests were executed with the Go race detector enabled.

Windows host static analysis and compilation completed
successfully.

Integrated Hyper-V acceptance demonstrated:

- Eight concurrent TCP relay sessions.
- Rejection of an additional session at capacity.
- Cancellation of all eight sessions following guest
  transport disconnection.
- Completion of all five ordered runtime shutdown steps.
- Complete runtime handler release.
- Independent runtime recovery without restarting
  the Windows host.
- Controlled host termination with four active TCP sessions.
- Controlled host termination while waiting for a VM.
- Successful process exit with exit code zero in both
  controlled host shutdown scenarios.

All 12 integrated acceptance criteria passed.

The guest disconnect scenario recorded a runtime shutdown
duration of 4.0202 milliseconds with eight active handlers
at shutdown entry.

The controlled host interrupt scenario recorded a runtime
shutdown duration of 737.2 microseconds after four active
relay sessions had already been canceled.

Both scenarios completed with zero remaining active
runtime handlers.

These measurements are individual observations and do not
establish general performance guarantees.

The pinned gVisor implementation retains two identified
lifecycle limitations:

- Asynchronous forwarder handler startup without
  synchronous runtime admission.
- TCP endpoint creation without direct context cancellation.

No additional gVisor dependency patch was introduced.

Component-level shutdown failure handling was validated
through automated fault injection.

Actual host termination following a deliberately blocked
gVisor shutdown remains unvalidated.

Integrated blocked-write cancellation and complete service
shutdown error propagation also remain open.

Controlled host shutdown currently covers Ctrl+C handling,
not Windows Service Control or forced process termination.

External forwarding remains disabled.

#### Security boundaries and limitations

The bounded local TCP echo service operates entirely inside
the isolated gVisor network stack.

The integrated streaming relay connects exclusively to a
dedicated native TCP loopback test service created by the
host process.

The experiment does not establish connections to external
network destinations or existing host network services.

No guest-provided address is used as a native connection
target.

External forwarding remains disabled.

The TCP policy applies to forwarded connection requests
and does not replace the independently configured
internal HTTP, UDP, and DNS services.

The results demonstrate experimental policy enforcement
within the isolated network, not enforcement of Windows
or organizational network policies.

Successful local relay validation does not establish
authorization for external network connectivity.

Remaining evaluation:

- Authorized external TCP connectivity.
- Host and organizational network policy compliance.
- Automated integrated Hyper-V data-path tests.
- Concurrent integrated relay sessions under load.
- Cancellation during blocked writes.
- Cancellation of multiple simultaneous gVisor relay sessions.
- Explicit relay deadline and transfer failure validation.
- Cancellation during TCP endpoint creation.
- Synchronization of late-starting forwarder handlers.
- Runtime shutdown failure handling.
- Host process shutdown and operating system signal handling.
- Session termination reason logging.
- Sustained throughput and resource consumption benchmarking.
- Production connection lifecycle and resource management.
- Declarative guest network and service configuration.
- External UDP and DNS requirements.
- Recovery across operating system and network changes.
- Multi-VM isolation.
- Docker and development tool compatibility.
- Upstream review and acceptance of the TAP persistence patch.
- Adoption of an upstream release containing the fix.

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/main/experiments/controlled-connectivity/README.md)

### Preliminary Assessment

Selective reuse of gvisor-tap-vsock and gVisor components
is a promising approach.

Experimental validation demonstrates that transparent
guest networking and destination-based TCP policy
enforcement can be implemented within an isolated
network without developing a custom network stack.

The integrated streaming relay additionally demonstrates
that the existing gVisor data path can be connected to
native host-side TCP connections.

Byte-exact bidirectional payload transfers of up to 8 MiB
per direction were validated under Hyper-V while retaining
the existing experimental session limits.

Automatic transport recovery and persistent guest network
configuration were demonstrated following a host process
restart.

Independent network runtimes additionally demonstrated
controlled session cancellation, resource cleanup, and
connectivity recovery following guest transport disconnection
without restarting the Windows host process.

Runtime lifecycle hardening additionally demonstrated
concurrent cancellation of eight established TCP relay
sessions, complete handler release, independent runtime
recovery, and controlled Windows host termination.

The remaining lifecycle limitations concern asynchronous
gVisor forwarder admission, pending TCP endpoint creation,
integrated blocked-write behavior, and exceptional
shutdown conditions.

The results support continued evaluation of the existing
networking architecture without establishing production
readiness.

The runtime lifecycle remains experimental, particularly
for concurrent session cancellation and endpoint creation
during shutdown.

The experiments have not yet demonstrated authorized
external connectivity, host network policy compliance,
multi-VM isolation, or production-ready lifecycle
management.

Further practical validation and comparison with
alternative approaches are required before selecting
the final architecture.

## Decision

Pending evaluation.

The final architecture decision will be recorded
in [ADRs](adr/README.md).
