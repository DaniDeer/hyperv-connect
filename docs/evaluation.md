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

Integrated full-duplex relay streaming, cancellation under
blocked relay load, and host-side relay integration remain
pending.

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

#### Security boundaries and limitations

The local TCP echo service operates entirely inside
the isolated gVisor network stack.

The experiment does not establish outgoing Windows
network connections. External forwarding remains disabled.

The TCP policy applies to forwarded connection requests
and does not replace the independently configured
internal HTTP and DNS services.

The results demonstrate experimental policy enforcement
within the isolated network, not enforcement of Windows
or organizational network policies.

Remaining evaluation:

- Host-side relay validation in an authorized environment.
- Host and organizational network policy compliance.
- Automated data-path integration tests.
- Integrated full-duplex relay streaming and cancellation.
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

The experiments have not yet demonstrated external
connectivity, host network policy compliance, or
production-ready lifecycle management.

Further practical validation and comparison with
alternative approaches are required before selecting
the final architecture.

## Decision

Pending evaluation.

The final architecture decision will be recorded
in [ADRs](adr/README.md).
