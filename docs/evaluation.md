# Technology Evaluation

## Record Status

This document preserves the historical technology evaluation
and research evidence.

Descriptions of implemented functionality, limitations,
and development priorities apply to their respective
research stages.

They do not necessarily describe the current project baseline.

Refer to the [architecture](architecture.md) and
[roadmap](roadmap.md) for current architectural contracts
and development priorities.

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

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/hvsock-transport/README.md)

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

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/tap-networking/README.md)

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

[Experiment source and documentation](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/virtual-networking/README.md)

### Controlled Connectivity

Status: External IPv4 TCP and native host address resolution
validated on 2026-12-05. Production suitability remains under
evaluation.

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

#### Stage 8 – Authorized external connectivity

Validated on 2026-12-05.

The controlled connectivity experiment extends the existing
gVisor networking data path with a generic IPv4 TCP gateway,
native host address resolution, automatic guest network
configuration, and declarative VM network policies.

##### Implementation

The external TCP data path reuses the existing Hyper-V socket
transport, Ethernet switch, gVisor network stack, runtime
lifecycle, session manager, and bidirectional streaming relay.

Native host TCP connections are established through an
independent transport implementation.

The destination policy is evaluated before endpoint creation
and again before the native external connection is established.

The generic IPv4 gateway supports multiple destination
addresses without registering an individual virtual network
address for each permitted target.

External forwarding requires explicit activation.

The default mode remains policy auditing without external
TCP forwarding.

##### Declarative configuration

The configuration supports:

- Explicitly authorized virtual machine identifiers.
- Named network policy profiles.
- VM-to-policy assignments.
- Independent TCP and UDP policies.
- IPv4 address and CIDR destination matching.
- Single ports and inclusive port ranges.
- Explicit allow and deny rules.
- Deny precedence and implicit default-deny behavior.
- Per-profile native host DNS resolution settings.

Configuration loading rejects unknown fields, unsupported
configuration versions, invalid rules, duplicate virtual
machine identifiers, and unknown policy assignments.

UDP policy evaluation is implemented and tested independently.
External UDP forwarding is not integrated into the runtime.

##### Native host address resolution

The DNS service uses the native host resolver for supported
address lookups.

The implementation supports:

- Local gateway address records.
- Native IPv4 and IPv6 address lookup interfaces.
- DNS requests over UDP and TCP.
- Bounded concurrent resolver requests.
- Lookup deadlines and runtime context cancellation.
- UDP response truncation and EDNS0 buffer limits.

Positive native IPv4 resolution was validated in the real
Hyper-V environment.

IPv6 address lookup behavior was validated with an injected
resolver, but positive native AAAA resolution remains
unvalidated in the real host environment.

The implementation is an address-resolution gateway rather
than a general-purpose DNS forwarding server.

##### Regression validation

All nine internal Go packages passed with the race detector
enabled.

Windows AMD64 cross-compilation and Windows integration
tests completed successfully.

Integration tests validated Ethernet frame transport,
generic IPv4 gateway forwarding, destination policy
enforcement, extended TCP sessions, bidirectional transfer,
and runtime cleanup.

A GitHub Actions regression workflow was implemented.
Its first execution remains pending.

##### Real Hyper-V acceptance

The final acceptance run used a Windows 11 host and a
NixOS 26.05 guest.

| Test area | Result |
| --- | --- |
| Host regression | 5 passed, 0 failed, 2 skipped |
| Guest network and service acceptance | 12 passed, 0 failed, 0 skipped |
| Transport recovery | 3 passed, 0 failed, 0 skipped |
| Host controlled shutdown | 21 passed, 0 failed, 3 skipped |

The external TCP acceptance verified successful communication
with an authorized HTTP endpoint and rejection of a destination
outside the configured policy.

Native host DNS resolution was validated over both guest DNS
transport protocols and through the guest system resolver.

Host-side relay counters confirmed bidirectional transfer
without relay or context errors.

An invalid zero-value VM identifier was rejected during
transport recovery.

##### Runtime recovery and shutdown

The guest connector was deliberately stopped and restarted
while the Windows host remained running.

The host destroyed the previous network runtime and
initialized an independent replacement runtime.

The observed guest connectivity recovery interval was
21 seconds, including manual connector restart.

This observation does not establish an automatic
reconnection latency or performance guarantee.

Controlled Windows host shutdown completed all five
ordered runtime cleanup steps and reported zero remaining
active handlers.

Complete shutdown evidence was captured using direct
stdout and stderr redirection.

##### Acceptance infrastructure

Reusable host, guest, and recovery scripts record
machine-readable TAP results.

The scripts were validated in the real Hyper-V environment
after correcting issues in PowerShell parameter syntax,
DNS output parsing, and curl error interpretation.

A PowerShell logging pipeline initially omitted final
shutdown messages. Direct file redirection captured the
complete shutdown sequence.

No Go runtime changes were required to resolve these
acceptance tooling issues.

The validated operating systems, dependencies, and binary
identities are recorded in the
[compatibility baseline](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/controlled-connectivity/tests/acceptance/COMPATIBILITY.md).

##### Evaluation boundaries

The results demonstrate authorized external IPv4 TCP
connectivity and native host address resolution within
the tested environment.

They do not demonstrate external UDP forwarding, IPv6
packet forwarding, concurrent multi-VM operation, general
application compatibility, or organizational policy compliance.

The architecture remains experimental.

#### Stage 9 – Real-world application compatibility

Stage 9 evaluated representative developer workflows
using the previously accepted controlled connectivity
implementation in a real Hyper-V environment.

##### Runtime startup

Reusable Windows host and Linux guest startup scripts
were implemented and validated.

The scripts provide a repeatable experimental startup
workflow, including persistent TAP preparation, native
DHCP configuration, runtime readiness checks, duplicate
startup prevention, and controlled shutdown.

Twelve practical startup acceptance checks passed
within the defined validation scope.

Managed service operation and additional lifecycle
failure scenarios remain subject to Stage 10 evaluation.

##### Application connectivity

The generic TCP forwarding implementation successfully
supported an existing authorized authentication proxy,
HTTP, HTTPS CONNECT, TLS 1.3, and HTTP/2.

Git repository discovery and cloning, Nix package
provisioning, Go module retrieval, and container registry
access completed successfully.

No application-specific networking code was required.

##### Reproducible development workflows

The hyperv-connect repository was cloned inside the guest.

Its pinned Nix development environment provided the
required Go 1.26.11 toolchain.

Go module retrieval and integrity verification completed
successfully, followed by successful execution of all
nine internal Go test packages.

This demonstrated a complete representative developer
workflow inside the evaluated NixOS guest.

##### Container registry compatibility

Skopeo successfully retrieved public container registry
metadata and downloaded an image into a local OCI layout.

The retrieved image layer matched the previously
inspected registry metadata.

This validates container image distribution workflows,
not running container network connectivity.

##### Guest integration findings

The application evaluation identified several guest
operating system integration requirements:

- System-wide application proxy configuration.
- Explicit Nix daemon proxy environment.
- Declarative activation of Nix experimental features.
- Local Nix build capability.
- Repository-pinned development toolchains.
- Explicit container image trust configuration.
- Managed service dependencies and readiness.

These requirements belong to declarative platform
integration rather than application-specific
networking implementations.

##### Evaluation result

The existing generic TCP data path successfully
supported all selected application acceptance scenarios.

Stage 9 is complete within its defined experimental
scope.

The next evaluation priority is declarative guest
platform integration, managed lifecycle operation,
and automatic connection recovery.

#### Stage 10.1 – Declarative guest networking

Validated on 2026-12-06 using a Windows 11 host and a
NixOS 26.05 developer workstation.

Reference commit: `8568644`.

##### Declarative integration

The guest networking module integrates the packaged
gvforwarder with native systemd-networkd configuration.

The operating system manages the persistent TAP interface,
MAC address, MTU, DHCP client, routing, and DNS integration.

The guest forwarder is responsible for Ethernet transport
rather than operating system network configuration.

The integration does not require imperative TAP preparation,
manual IP configuration, or an additional DHCP client.

##### Offline deployment acceptance

The networking module was integrated into a downstream
NixOS developer platform and deployed to an existing
development workstation.

The deployment used the existing signed incremental
offline update mechanism.

Results:

- Successful baseline and target closure validation.
- 1305 store paths in both system closures.
- 49 new store paths in the incremental update.
- Compressed incremental archive size of 4150244 bytes.
- Successful deployment signature verification.
- Successful offline registration of a new system generation.
- Successful boot into the updated system.
- Previous system generation retained.

The existing offline deployment implementation did not
require modifications for this integration.

The acceptance environment was an existing development
workstation rather than a fresh independently enrolled
installation.

##### Declarative network initialization

The updated guest successfully initialized its network
configuration before starting the guest forwarder.

Results:

- Automatic creation of the persistent TAP interface.
- Correct interface ownership, MAC address, and MTU.
- Interface administratively enabled without carrier.
- No dependency on an established transport connection.
- No requirement for the TAP interface to be online during boot.
- Successful startup of systemd-networkd and systemd-resolved.
- Successful startup of the existing authentication proxy.
- Availability of the packaged guest forwarder.

No manual network configuration was required after boot.

##### Runtime connectivity

The guest forwarder was started manually using the
declaratively provisioned TAP interface.

Runtime acceptance demonstrated:

| Test | Result |
| --- | --- |
| Authorized VM transport connection | PASS |
| Persistent TAP attachment | PASS |
| Automatic carrier detection | PASS |
| Native DHCP address acquisition | PASS |
| Automatic default route configuration | PASS |
| Configured DHCP route metric | PASS |
| Automatic DNS server configuration | PASS |
| Native gateway HTTP connectivity | PASS |
| Local gateway DNS resolution | PASS |
| Declarative application proxy environment | PASS |
| Declarative Nix daemon proxy environment | PASS |
| Authorized external HTTP connectivity | PASS |
| HTTPS CONNECT and TLS verification | PASS |
| Nix binary cache substitution | PASS |
| Downloaded package execution | PASS |

The Nix package acceptance used a previously absent
package from a pinned Nixpkgs revision.

Local builds were disabled for the acceptance command.
The downloaded store path was successfully validated
and the package executed.

Host audit logs confirmed authorized external TCP
connections and successful relay completion.

No host policy changes, temporary proxy environment
overrides, or guest service restarts were required.

##### Declarative network lifecycle

The guest forwarder was deliberately stopped while the
Windows host connector remained active.

systemd-networkd automatically detected carrier loss and
removed the DHCP address and associated routes.

systemd-resolved removed the DHCP-provided DNS server
and DNS default route.

The persistent TAP interface retained its interface index,
MAC address, MTU, and administrative state.

The authentication proxy remained active with the same
process identifier and zero service restarts.

After manually restarting the guest forwarder:

- The host authorized the replacement transport connection.
- The existing TAP interface regained carrier.
- Native DHCP automatically restored the IPv4 address.
- Native routing automatically restored the default route.
- Native DNS configuration was restored.
- Gateway HTTP connectivity recovered.
- HTTPS proxy connectivity recovered.
- TLS certificate verification remained successful.
- The authentication proxy continued without a restart.

No imperative network recovery operations were required.

##### Open observations

An initial connection attempt reported a zero-value VM
identifier and was rejected by the host authorization policy.

The guest forwarder automatically retried and established
an authorized connection.

The cause of the initial zero-value identifier remains
unresolved. Authorization requirements were not relaxed.

Local gateway DNS resolution succeeded, but the tested
external hostname did not return the requested address
records through the native host resolver.

External HTTP and HTTPS connectivity through the
authorized authentication proxy remained functional.

This does not establish general external DNS availability.

##### Evaluation result

Stage 10.1 is complete within its defined declarative
guest networking acceptance scope.

Native operating system components successfully manage
network provisioning, DHCP, routing, DNS configuration,
carrier loss, and network configuration recovery.

The guest forwarder does not need to implement these
operating system responsibilities.

Managed forwarder startup, process supervision, recovery
after host failure, and additional operating system
lifecycle scenarios remain subject to Stage 10.2 and
subsequent evaluation.

Fresh workstation enrollment and execution of an actual
system generation rollback remain unvalidated in this
acceptance run.

The results do not establish production readiness,
general organizational policy compliance, or authorization
for additional external destinations.

#### Guest forwarder persistence hardening

Validated on 2026-12-07 following completion of Stage 10.1.

##### Upstream contribution

The optional TAP persistence implementation was submitted
upstream through
[gvisor-tap-vsock PR #799](https://github.com/containers/gvisor-tap-vsock/pull/799),
addressing
[issue #798](https://github.com/containers/gvisor-tap-vsock/issues/798).

Automated code review identified three additional stability
issues involving dynamically allocated or truncated interface
names.

With persistence enabled, an empty interface name or an
allocation template can cause Linux to assign a different
interface name from the configured value.

Subsequent interface lookup can fail, allowing additional
persistent TAP interfaces to accumulate across retries.

Linux interface names are limited to 15 bytes, excluding
the terminating null byte.

An overlong interface name can be truncated during TAP
creation, causing the same interface lookup failure.

All three review findings were addressed through startup
parameter validation.

| Upstream commit | Change |
| --- | --- |
| `902626cb` | Add optional TAP interface persistence |
| `b1d341d7` | Reject empty interface names with persistence |
| `fdc7d199` | Reject interface name allocation templates with persistence |
| `b201ff9c` | Reject overlong interface names with persistence |

When persistence is enabled, the forwarder now requires
a non-empty interface name without percent characters
and with a maximum length of 15 bytes.

The length validation uses the byte length rather than
the Unicode character count.

Validation occurs before network operations and before
entering the transport retry loop.

The original behavior without persistence remains
unchanged by the new validation.

Help and version handling remain available independently
of the persistence parameter validation.

All four upstream commits include DCO sign-off.

All three review corrections were published to the existing
upstream pull request.

Final upstream acceptance and merge remain pending.

##### Local package synchronization

All three review corrections were incorporated into the
existing local gvforwarder v0.9.1 patch.

The patch was regenerated directly from the hash-pinned
upstream source.

The regenerated patch passed exact source applicability
validation without reported offsets.

The resulting Nix package was built successfully.

No changes to the upstream version, source hash, package
definition, or locked dependencies were required.

| Property | Result |
| --- | --- |
| Package version | `v0.9.1` |
| Build architecture | `x86_64-linux` |
| Patch application | PASS |
| Package construction | PASS |
| Source and dependency integrity | PASS |

Validated package store path:

```text
/nix/store/bkwy2fv1yjkis28rc4rv7pqans1ajb3r-gvforwarder-0.9.1
```

Validated executable SHA256:

```text
cf956c8a5de59bcfe46bbb8293d7c5985afd017c077e6f6e1bd17689edbfe67d
```

This executable differs from the previously validated
Stage 10.1 runtime binary.

##### Automated CLI regression validation

A reusable Nix flake check was introduced in
`nix/tests/guest-forwarder-cli.nix`.

The check validates the packaged executable rather than
a separately constructed development binary.

| Validation group | Passed | Total |
| --- | --- | --- |
| Executable availability | 1 | 1 |
| Required CLI flags | 6 | 6 |
| Invalid persistent interface names | 8 | 8 |
| Valid 15-byte boundary cases | 2 | 2 |
| Non-persistent compatibility | 1 | 1 |
| Version compatibility | 4 | 4 |
| Total | 22 | 22 |

The following invalid interface names were tested with
persistence enabled:

| Interface name | Expected exit status | Result |
| --- | --- | --- |
| Empty string | 1 | PASS |
| `tap%d` | 1 | PASS |
| `tap%02d` | 1 | PASS |
| `tap%` | 1 | PASS |
| `%d` | 1 | PASS |
| `abcdefghijklmnop` | 1 | PASS |
| `abcdefghijklmnopqrstuvwxyz` | 1 | PASS |
| `äbcdefghijklmno` | 1 | PASS |

Each invalid invocation returned the expected validation
message before reaching the command timeout.

Positive boundary validation also confirmed:

| Interface name | Byte length | Startup validation |
| --- | --- | --- |
| `abcdefghijklmno` | 15 | PASS |
| `äbcdefghijklmn` | 15 | PASS |

Both valid boundary cases passed startup validation and
exited through the existing loopback interface check
before transport connection or TAP creation.

An overlong interface name was not rejected by the new
length validation when persistence was disabled.

Version handling also remained available with an overlong
interface name.

The positive startup checks succeeded in the local Nix
build environment without additional sandbox configuration
changes.

The new check is registered for both supported Linux
architectures and integrated into the existing Nix
integration CI workflow.

Local validation additionally confirmed:

- All 30 existing guest network evaluation checks passed.
- All 22 automated guest forwarder CLI checks passed.
- Cross-architecture flake evaluation succeeded.
- Nix formatting validation reported no errors.
- GitHub Actions workflow validation reported no errors.
- The flake lock remained unchanged.

The combined local validation baseline contains
52 successful automated checks.

Native binary execution was validated on x86_64-linux.
Native aarch64-linux execution remains unvalidated.

##### Acceptance boundaries

The new validation addresses all three reported interface
allocation and truncation failure modes.

Positive boundary validation establishes startup parameter
acceptance rather than successful TAP creation for every
tested interface name.

It does not establish comprehensive persistent TAP
resource lifecycle correctness for other failure scenarios.

The corrected executable has not yet been practically
validated under Hyper-V.

Remote CI execution of the expanded validation workflow
completed successfully.

| Property | Result |
| --- | --- |
| Source revision | `d0fd10d842c457fb39f0fdea382c92ad7e92f402` |
| GitHub Actions run | [47790486008](https://github.com/DaniDeer/hyperv-connect/actions/runs/47790486008) |
| Workflow | Nix Integration |
| Result | SUCCESS |

The remote CI validation does not replace practical
Hyper-V acceptance of the corrected executable.

Practical acceptance of the corrected executable will
be combined with Stage 10.2 managed guest lifecycle
integration.

The historical Stage 10.1 runtime acceptance remains
associated with its originally tested implementation
and executable.

#### Stage 10.2 – Managed guest lifecycle

Implementation and local validation completed on 2026-12-07.

Integrated Hyper-V runtime acceptance remains pending.

##### Managed guest integration

The existing declarative NixOS module was extended with
optional guest forwarder process management.

The implementation preserves the network configuration
responsibilities established during Stage 10.1.

The managed service is disabled by default.

Existing configurations retain manual forwarder operation
unless managed operation is explicitly enabled.

The following module options were introduced:

| Option | Default |
| --- | --- |
| `forwarder.enable` | `false` |
| `forwarder.endpoint` | `vsock://2:1024/connect` |
| `forwarder.restartSec` | `5` |
| `forwarder.tapReadyTimeoutSec` | `30` |

Restart delay and TAP readiness timeout values are
restricted to integers between 1 and 300 seconds.

The endpoint option restricts the configured transport
format to vsock endpoints using the connect path.

Numeric context identifier and port bounds are not
independently validated by the module.

See [ADR 0006](adr/0006-managed-guest-forwarder-lifecycle.md)
for the managed lifecycle architecture decision.

##### TAP readiness helper

A separately packaged Bash helper was introduced in
`nix/packages/tap-readiness.nix`.

The helper validates existing Linux sysfs attributes
without creating or modifying network interfaces.

The validated properties include:

- Interface availability.
- Ethernet interface type.
- TAP device type.
- Enabled persistence.
- Single-queue configuration.
- Expected owner and group.
- Expected MAC address.
- Expected MTU.
- Administrative UP state.

Carrier availability and IP connectivity are not
required for successful readiness validation.

The helper waits for the configured properties to become
available within the configured readiness timeout.

An unsuccessful readiness check returns a nonzero exit
status and reports the last observed failure reason.

The regular helper package uses a fixed sysfs root.

A build-time parameter permits isolated test packages
to use simulated sysfs attributes without allowing
runtime replacement of the regular sysfs root.

##### Managed systemd service

The optional service is named `hyperv-connect.service`.

It directly executes the existing packaged guest forwarder
after successful TAP readiness validation.

No additional long-running supervisor process is required.

| Service property | Configuration |
| --- | --- |
| Type | `exec` |
| Boot target | `multi-user.target` |
| Required dependency | `systemd-networkd.service` |
| Restart policy | `always` |
| Default restart delay | 5 seconds |
| Default readiness timeout | 30 seconds |
| Default startup timeout | 35 seconds |
| Shutdown timeout | 10 seconds |
| Start rate limit | Disabled |
| Kill mode | `control-group` |
| Termination signal | `SIGTERM` |
| User and group | `root` |
| Capability bounding set | `CAP_NET_ADMIN` |
| Ambient capabilities | `CAP_NET_ADMIN` |
| No new privileges | Enabled |

The service startup timeout is derived from the configured
TAP readiness timeout plus five seconds.

The forwarder uses persistent and preconfigured TAP mode.

Native DHCP, routing, and DNS configuration remain
under systemd-networkd ownership.

The service does not depend on network-online.target.

Service shutdown does not explicitly delete or
reconfigure the persistent TAP interface.

##### Recovery and resource ownership

The implementation separates three recovery mechanisms:

| Component | Recovery responsibility |
| --- | --- |
| gvforwarder | Transport reconnection |
| systemd | Process restart |
| systemd-networkd | Network configuration recovery |

The existing forwarder retries completed transport
failures after a one-second delay.

The service manager restarts a terminated forwarder
after the configured process restart delay.

The systemd start rate limit is disabled to permit
continued recovery attempts following repeated failures.

A running service indicates process availability
rather than successful host connectivity.

Manual and managed forwarder operation must not
run concurrently on the same TAP interface.

##### Automated TAP readiness validation

The reusable readiness check is implemented in
`nix/tests/tap-readiness.nix`.

The check executes the packaged helper against isolated
sysfs fixtures.

| Validation group | Passed | Total |
| --- | --- | --- |
| Successful readiness validation | 4 | 4 |
| Missing interface and attributes | 2 | 2 |
| Invalid TAP configuration | 11 | 11 |
| Invalid command-line parameters | 9 | 9 |
| Delayed readiness | 1 | 1 |
| Total | 27 | 27 |

The tests confirmed successful readiness validation
with carrier present, absent, or without a carrier
attribute in the test fixture.

Invalid interface properties and malformed command-line
parameters were rejected.

A delayed administrative state transition was successfully
detected within the configured timeout.

These tests validate helper behavior against simulated
attributes rather than actual kernel TAP devices.

##### Automated managed service evaluation

The reusable service evaluation check is implemented in
`nix/tests/guest-service-evaluation.nix`.

The check evaluates disabled, manual, managed, and
customized NixOS configurations.

| Validation group | Passed | Total |
| --- | --- | --- |
| Backward compatibility | 5 | 5 |
| Service activation and dependencies | 5 | 5 |
| Executable and argument configuration | 4 | 4 |
| Process lifecycle | 11 | 11 |
| Service identity and capabilities | 5 | 5 |
| Native network management | 4 | 4 |
| Complete system evaluation | 2 | 2 |
| Total | 36 | 36 |

The evaluation confirmed that managed operation remains
disabled by default.

Default and customized service commands, dependency
configuration, restart behavior, startup and shutdown
timeouts, and capability restrictions were validated.

The existing declarative TAP and native DHCP
configuration remained available in managed mode.

The evaluated configurations produced complete
NixOS system derivation paths.

Configuration evaluation does not establish successful
runtime execution of the generated systemd service.

##### Combined regression validation

All four Nix integration checks were successfully
validated against the current implementation.

| Flake check | Passed | Total |
| --- | --- | --- |
| `guest-network-evaluation` | 30 | 30 |
| `guest-forwarder-cli` | 22 | 22 |
| `tap-readiness` | 27 | 27 |
| `guest-service-evaluation` | 36 | 36 |
| Total | 115 | 115 |

Stage 10.2 adds 63 automated checks to the previously
validated 52-check regression baseline.

Additional local validation confirmed:

- Cross-architecture flake evaluation succeeded.
- Nix formatting validation succeeded.
- GitHub Actions workflow validation succeeded.
- Git whitespace validation succeeded.
- The existing guest forwarder package remained unchanged.
- The existing guest forwarder patch remained unchanged.
- Both previous regression test definitions remained unchanged.
- The flake lock remained unchanged.

The new checks are registered for x86_64-linux
and aarch64-linux.

Native check execution was validated on x86_64-linux.

Native aarch64-linux execution remains unvalidated.

Both new checks were integrated into the existing
Nix integration CI workflow.

Remote CI execution of the Stage 10.2 implementation
remains pending.

##### Acceptance boundaries

The automated validation establishes helper behavior
and declarative configuration correctness.

It does not establish integrated runtime correctness
under Hyper-V.

The following limitations remain:

- Readiness validation uses simulated kernel attributes.
- TAP availability is not guaranteed after startup.
- Readiness validation is not repeated by the helper
  during internal forwarder reconnect attempts.
- Preconfigured TAP mode does not independently require
  an already existing interface.
- Single-queue attachment exclusivity remains unvalidated.
- The service does not prevent arbitrary manually started
  forwarder processes.
- The transport implementation does not configure an
  explicit per-attempt connection timeout at its call site.
- Recovery from indefinitely blocked transport operations
  is not guaranteed.
- Successful execution with restricted capabilities
  remains unvalidated under Hyper-V.

Practical acceptance must cover:

- Declarative integration into the developer platform.
- Signed incremental offline deployment.
- Successful automatic service startup.
- Real kernel TAP readiness attributes.
- Execution with the configured capability restrictions.
- Guest boot without an available host connector.
- Recovery when the host connector becomes available.
- Recovery following host connector termination and restart.
- Recovery following unexpected forwarder termination.
- Controlled service shutdown and persistent TAP retention.
- Prevention of competing TAP attachments.
- Native DHCP, routing, and DNS cleanup and recovery.
- Authentication proxy continuity.
- Guest operating system reboot behavior.

The hardened forwarder executable introduced after
Stage 10.1 must also be included in this acceptance.

Stage 10.2 implementation and local automated validation
are complete.

Downstream deployment, remote CI validation, and practical
Hyper-V runtime acceptance remain open.

#### Security boundaries and limitations

The controlled connectivity experiment supports isolated
local test modes and explicitly activated external TCP
forwarding.

VM authorization and network destination policies are
independent of the underlying transport implementation.

The configured network policy controls forwarded TCP
connection requests. It does not replace Windows security
controls or organizational network policies.

Internal HTTP, UDP, DHCP, and DNS services operate within
the virtual network and have independent service behavior.

Native host address resolution is explicitly configurable
per network profile.

External TCP forwarding was validated using explicitly
authorized test destinations.

Successful external connectivity does not establish
authorization for additional destinations or demonstrate
general organizational policy compliance.

Remaining evaluation:

- Host and organizational network policy compliance.
- External UDP forwarding and IPv6 packet forwarding.
- Broader DNS protocol support.
- Application-specific proxy compatibility.
- Concurrent integrated relay sessions under sustained load.
- Integrated cancellation during blocked gVisor writes.
- Integrated relay deadline and transfer failure validation.
- Cancellation during TCP endpoint creation.
- Synchronization of late-starting forwarder handlers.
- Complete internal service shutdown error propagation.
- Host-level fault injection for incomplete runtime cleanup.
- Operating system shutdown and service lifecycle integration.
- Expected transport closure logging.
- Sustained throughput and resource consumption benchmarking.
- Production connection lifecycle and resource management.
- Integrated runtime acceptance of the managed guest forwarder service.
- Real kernel TAP readiness validation and attachment exclusivity.
- Managed service execution with restricted Linux capabilities.
- Bounded recovery from blocked transport operations.
- External DNS resolution in the evaluated guest environment.
- Initial zero-value VM identifier during connection startup.
- Fresh workstation enrollment and offline rollback acceptance.
- Recovery across operating system and network changes.
- Concurrent multi-VM isolation.
- Docker and development tool compatibility.
- Final upstream review, acceptance, and merge of the TAP persistence patch.
- Adoption of an upstream release containing the fix.
- Remote CI validation of the Stage 10.2 integration checks.
- Native aarch64-linux execution of the Nix integration checks.
- Practical Hyper-V acceptance of the hardened guest forwarder executable.

See the [controlled connectivity experiment](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/controlled-connectivity/README.md)
for implementation details and acceptance procedures.

### Preliminary Assessment

Selective reuse of gvisor-tap-vsock and gVisor components
remains a promising architecture candidate.

Experimental validation demonstrates that transparent guest
networking, destination-based policy enforcement, native
host TCP connections, and native host address resolution
can be integrated without implementing a custom network stack.

The isolated experiments established bidirectional payload
integrity, concurrent TCP sessions, session capacity
enforcement, and controlled runtime cancellation.

The subsequent external connectivity experiment demonstrated
a generic IPv4 gateway with declarative VM network policies
and native host connectivity.

Automatic guest network configuration, transport recovery,
and controlled host shutdown were validated in a real
Hyper-V environment.

Reusable regression and acceptance tests provide a baseline
for evaluating future dependency and operating system updates.

Declarative NixOS guest integration subsequently validated
persistent TAP provisioning, native systemd-networkd DHCP
and routing, systemd-resolved integration, and automatic
network configuration recovery following carrier changes.

A signed incremental offline update successfully deployed
the integration to an existing development workstation.

The evaluated authentication proxy and Nix daemon operated
using declaratively configured proxy settings.

Optional managed guest forwarder process supervision
has been implemented using native systemd integration.

The managed service preserves the declarative network
configuration responsibilities established during Stage 10.1.

The implementation and its regression baseline have been
validated through 115 local automated checks.

Downstream platform integration, signed offline deployment,
and integrated managed lifecycle acceptance are the next
evaluation priorities.

The remaining lifecycle limitations concern asynchronous
gVisor forwarder admission, pending TCP endpoint creation,
integrated blocked-write behavior, and exceptional shutdown
conditions.

External UDP forwarding, IPv6 forwarding, broader application
compatibility, concurrent multi-VM operation, and organizational
policy compliance remain open.

The results support continued evaluation of the existing
networking architecture without establishing production
readiness.

Further practical validation and comparison with alternative
approaches are required before selecting the final architecture.

## Observability Integration Qualification

### Qualification Record

The automated native acceptance sequence completed
successfully on 2026-12-18.

| Property | Qualified value |
| --- | --- |
| Source revision | `dfb23c05ef13d4c371e3085d44db330cb5a781cc` |
| Source tree | `41b9255ca543227bd7157c57b8b096f847140c8a` |
| Source state | Clean |
| Build target | Windows amd64, CGO disabled |
| Go toolchain | 1.26.12 |
| Windows environment | Windows 11 Enterprise, build 26200 |
| PowerShell | 5.1 |
| Guest environment | NixOS 26.05, x86_64 |
| Guest kernel | 6.18.64 |
| Native acceptance | Passed |

The [qualified source revision](https://github.com/DaniDeer/hyperv-connect/commit/dfb23c05ef13d4c371e3085d44db330cb5a781cc)
was built from a clean committed source tree.

Acceptance archive SHA256:

`1c455e8a30ef15c8f01e8d1901ba4e034a137053284d3ef783aa8d37d3ffebba`

Archive integrity was verified on both operating systems.
All 25 manifest-protected artifacts passed verification.

### Local Regression Qualification

| Acceptance regression suite | Passed |
| --- | ---: |
| Network probes | 22 |
| Managed recovery | 11 |
| Guest orchestrator | 46 |
| Host orchestrator | 64 |
| Total | 143 |

The infrastructure quality gate passed at the qualified
revision. The final complete canonical quality gate and
hosted CI qualification remain separate integration steps.

### Native Acceptance Results

| Acceptance area | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Initial Windows regression | 9 | 0 | 1 |
| Initial guest connectivity | 10 | 0 | 2 |
| Managed transport recovery | 3 | 0 | 0 |
| Recovered guest connectivity | 10 | 0 | 2 |
| Final Windows acceptance | 13 | 0 | 3 |

The skips matched the defined acceptance profiles.
Dedicated network probes covered the external TCP checks
omitted from the guest connectivity reports.

The final Windows report omitted regression suites already
executed during the initial host preflight.

The native acceptance sequence established:

- Successful host startup and independent exit observation.
- Managed guest startup and gateway readiness.
- Local HTTP, UDP echo, and DNS connectivity.
- Authorized internal enterprise DNS resolution.
- Authorized external TCP and UDP connectivity.
- TCP and UDP destination policy rejection.
- UDP flow expiration and subsequent guest socket reuse.
- Managed transport interruption and recovery.
- Recovered guest connectivity and host flow evidence.
- A fresh active UDP metric snapshot before host shutdown.
- Controlled host shutdown with an active UDP flow.
- Structured console and managed file logging.
- Matching critical evidence across both logging sinks.
- Final runtime lifecycle and metric validation.
- Successful independent host exit evidence.
- Successful managed guest service cleanup.

Both orchestrators reported successful completion.

The independent host exit evidence passed validation,
including exit code zero and closed console log integrity.

The guest service ended in the inactive and dead states
with a successful service result.

### UDP and Recovery Observations

| Measurement | Initial probes | Recovered probes |
| --- | ---: | ---: |
| Successful TCP connections | 2 | 2 |
| Sent UDP datagrams | 4 | 1 |
| Received UDP datagrams | 4 | 1 |
| Sent UDP bytes | 132 | 33 |
| Received UDP bytes | 492 | 123 |

The initial UDP probe retained its guest socket across
the host flow idle timeout and completed another transfer
after host evidence confirmation.

The managed transport recovery observation was one second.
This is a functional observation from one acceptance run,
not a statistically qualified recovery latency measurement.

The authorized upstream UDP DNS probe received the expected
NXDOMAIN response. It established bidirectional transport,
not successful public DNS resolution.

### Automation Qualification History

| Revision | Result | Observation |
| --- | --- | --- |
| `835c85e` | Passed | Manual native observability acceptance |
| `009899e` | Failed | Interactive sudo foreground terminal access |
| `5648262` | Failed | UDP checkpoint input normalization |
| `dfb23c0` | Passed | Complete automated native acceptance |

The first automated run exposed an interactive sudo
authorization failure. Foreground terminal access was
restored and covered by guest orchestration regression tests.

The second automated run confirmed the sudo correction
but exposed incorrect newline normalization in the UDP
checkpoint confirmation.

The input normalization defect was reproduced independently
of the native environment. Regression tests demonstrated
the expected failures before correction and passed afterward.

The final native run confirmed both corrections without
changing the production networking components.

An earlier diagnostic run also observed an unexpected
transport failure that did not recur in the successful
manual or final automated acceptance runs.

Its underlying cause remains unresolved.

Failed-run evidence remains separate from successful-run
evidence and must not be overwritten.

### Qualification Boundaries

The successful run establishes functional native acceptance
for the tested single-VM configuration.

The following remain outside this qualification:

- Representative observability CPU and memory overhead.
- Logging throughput and sustained resource consumption.
- Performance distributions and sustained load behavior.
- Complete enterprise DNS and resolver fallback behavior.
- Public DNS resolution in the evaluated enterprise environment.
- Recovery across operating system and VPN changes.
- Concurrent multi-VM operation.
- External telemetry exporters and production trace correlation.
- Final hosted CI, pull request review, and integration.
- Production readiness and versioned release authorization.

The acceptance results do not establish authorization
for additional network destinations.

Raw runtime evidence, local configuration profiles,
enterprise endpoints, and environment-specific identifiers
remain outside the repository.

This record preserves sanitized qualification results.
The original native reports and logs remain locally retained.

## Observability Performance Qualification

### Qualification Record

The representative performance qualification was completed
on 2026-12-18.

| Property | Qualified value |
| --- | --- |
| Integrated benchmark revision | `58214bf` |
| Native performance revision | `8b834396ef89fbbe3848818bbb48da858bf66279` |
| Native source tree | `efe324ff3b29ce6ccc30a74f7a214d41e797c49f` |
| Go toolchain | 1.26.12 |
| Linux benchmark CPU | Intel Xeon Platinum 8370C |
| Linux logical processors available | 2 |
| Windows benchmark CPU | Intel Core i7-13850HX |
| Windows physical cores | 20 |
| Windows logical processors | 28 |
| Guest environment | NixOS 26.05, x86_64 |
| Guest kernel | 6.18.64 |
| Hosted CI at native performance revision | Passed |
| Native performance shutdown | Passed |

The checksum-verified native acceptance archive was built
from a clean source tree.

Archive SHA256:

`2b00f7119fca316d16a02bf400ed9386c6b2b800bb0a635063d4e49e1fb53624`

### Integrated Forwarding Benchmarks

The integrated benchmarks exercise the networking stack,
virtual Ethernet transport, native loopback endpoints,
TCP and UDP forwarding, and payload verification.

They do not require a physical network or an external server.

Measurements were repeated five times with a 500 ms benchmark
duration and GOMAXPROCS values of one and two.

The performance runs did not enable the race detector.
Separate race-enabled smoke tests passed.

The following values represent median bidirectional
application payload goodput in decimal MB/s.

| Workload | Linux, CPU 1 | Linux, CPU 2 | Windows, CPU 1 | Windows, CPU 2 |
| --- | ---: | ---: | ---: | ---: |
| TCP 64 B | 2.23 | 1.69 | 1.06 | 0.62 |
| TCP 1 KiB | 31.16 | 24.81 | 17.83 | 10.06 |
| TCP 16 KiB | 76.29 | 67.16 | 58.62 | 49.51 |
| TCP 64 KiB | 82.66 | 75.59 | 63.26 | 59.80 |
| UDP 64 B | 3.98 | 3.36 | 1.82 | 1.12 |
| UDP 512 B | 30.20 | 21.90 | 15.82 | 8.10 |
| UDP 1200 B | 62.26 | 48.31 | 30.48 | 13.71 |

Parallel forwarding was measured with one, two, four,
and eight workers across the configured processor counts.

| Protocol | GOMAXPROCS | Workers | Linux MB/s | Windows MB/s |
| --- | ---: | ---: | ---: | ---: |
| TCP | 1 | 1 | 76.47 | 78.48 |
| TCP | 1 | 2 | 79.35 | 58.45 |
| TCP | 1 | 4 | 75.73 | 68.50 |
| TCP | 2 | 2 | 69.53 | 75.03 |
| TCP | 2 | 4 | 74.30 | 55.27 |
| TCP | 2 | 8 | 77.38 | 85.02 |
| UDP | 1 | 1 | 65.48 | 34.97 |
| UDP | 1 | 2 | 68.67 | 24.54 |
| UDP | 1 | 4 | 68.30 | 32.83 |
| UDP | 2 | 2 | 68.48 | 36.36 |
| UDP | 2 | 4 | 73.56 | 38.74 |
| UDP | 2 | 8 | 72.75 | 46.32 |

All 150 native Windows forwarding benchmark samples passed.

TCP session benchmarks additionally include connection
establishment, payload transfer, connection termination,
and observed resource cleanup.

Session timing showed substantial scheduling variability
at GOMAXPROCS one. These results must not be interpreted
as isolated TCP connection establishment latency.

Differences between the Linux and Windows environments
are not controlled operating system comparisons.

### Observability Component Overhead

The hyperv-connect observability benchmarks compare
no-op and local telemetry configurations.

The following values are median microseconds per operation
at GOMAXPROCS one.

| Operation | No-op | Local |
| --- | ---: | ---: |
| TCP flow metrics | 2.896 | 4.632 |
| UDP flow metrics | 2.943 | 4.759 |
| TCP flow observer | 3.682 | 5.179 |
| UDP flow observer | 3.756 | 5.772 |
| TCP rejection | 0.704 | 1.062 |
| UDP rejection | 0.701 | 1.053 |

The corresponding local telemetry cases introduced no
additional median allocations per operation.

| Additional operation | Median duration |
| --- | ---: |
| Metric snapshot collection | 24.842 microseconds |
| Metric snapshot emission | 86.983 microseconds |
| Disabled snapshot emission | 8.796 nanoseconds |
| Local telemetry lifecycle | 20.880 microseconds |

Snapshot emission includes JSON encoding into a discard
destination rather than physical file I/O.

These measurements characterize application instrumentation.
They do not repeat standalone logging library qualification
or establish total native host telemetry overhead.

### Native Hyper-V Performance

The native measurement used the actual Hyper-V transport,
an isolated TCP streaming relay, and the internal UDP echo
service.

Local flow instrumentation and console logging were active.
Managed file logging and periodic metric output were not
configured in this isolated legacy test mode.

External UDP forwarding was exercised separately by the
integrated forwarding benchmarks.

No enterprise network destinations were required.

All 30 native guest workload phases completed successfully.

| Measurement | Result |
| --- | ---: |
| Requests | 337756 |
| Verified responses | 337756 |
| Timeouts | 0 |
| Late responses | 0 |

The following throughput and RTT values are medians of
the individual workload phase results.

Throughput counts successfully echoed application payload
bytes in both directions. RTT percentiles are medians of
per-phase percentiles, not pooled request percentiles.

| Workload | Workers | MB/s | P50 ms | P95 ms | P99 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| TCP 64 B | 1 | 0.225 | 0.521 | 0.790 | 1.256 |
| TCP 16 KiB | 1 | 38.696 | 0.757 | 1.238 | 3.175 |
| TCP 16 KiB | 4 | 49.236 | 2.346 | 5.112 | 8.034 |
| UDP 64 B | 1 | 0.374 | 0.282 | 0.596 | 1.166 |
| UDP 1200 B | 1 | 7.830 | 0.259 | 0.459 | 0.681 |
| UDP 1200 B | 4 | 21.798 | 0.390 | 0.673 | 1.263 |
| Repeated TCP 16 KiB | 4 | 46.823 | 2.506 | 5.273 | 7.088 |
| Repeated UDP 1200 B | 4 | 17.583 | 0.470 | 0.873 | 2.859 |

Repeated workloads alternated TCP and UDP load phases.
The active measurement period was approximately 90 seconds.

### Native Host Resource Consumption

The independent Windows process observer collected
315 resource samples over approximately 319 seconds.

Sampling intervals ranged from approximately 1.00 to
1.05 seconds.

CPU utilization was derived from cumulative process CPU
time and elapsed observation time.

Protocol-specific values include only sample intervals
fully contained within the corresponding guest workload
phases, assuming synchronized host and guest clocks.

| Operating state | Logical CPU equivalents | Total CPU capacity |
| --- | ---: | ---: |
| Initial idle | 0.00 | 0.00% |
| TCP workload | 2.39 | 8.55% |
| UDP workload | 0.71 | 2.55% |
| Combined workload window | 1.56 | 5.58% |
| Final idle | 0.00 | 0.00% |

Resource measurements describe the host connector process,
not the complete Windows host or guest virtual machine.

| Resource | Initial idle median | Maximum | Final idle median |
| --- | ---: | ---: | ---: |
| Working set, MiB | 67.84 | 85.94 | 82.84 |
| Private bytes, MiB | 56.07 | 76.18 | 73.08 |
| Threads | 8 | 28 | 28 |
| Handles | 168 | 320 | 312 |

Process resources stabilized above the initial idle baseline
during the final observation window.

No measurable CPU consumption was observed in the sampled
final idle intervals.

The elevated resource baseline does not establish a resource
leak or prove that retained resources are intentionally pooled.
Long-duration resource stability remains unqualified.

The independent process exit code was zero.
Closed console log hash verification and native lifecycle
validation passed.

The guest forwarder was stopped after measurement.

### Acceptance Tooling Corrections

The native measurement exposed two test infrastructure
limitations:

- Local gateway readiness depended on the guest proxy
  environment.
- Relative .NET file paths could resolve outside the current
  PowerShell working directory.

Direct local gateway connectivity was verified.

All 315 resource samples were recovered from the original
output file without repeating performance measurements.

The readiness procedure now explicitly excludes proxy use
for the isolated gateway check.

Resource evidence paths are resolved through the PowerShell
provider before opening the native file stream.

A regression test covers different PowerShell and process
working directories.

These corrections do not change production networking
behavior.

### Evidence Integrity

The original native reports remain locally retained.

| Native report | SHA256 |
| --- | --- |
| Windows forwarding log | `9c73b4a1a14d1d7db94aae8433d822f26850b3c434c2f8d94ca02021b4b0a46c` |
| Guest performance JSONL | `f4ee9df7da1065d79aed15f2e7ed92c0ed47db25f00608b05c989cf2ed31c82f` |
| Host resource JSONL | `0629087fae82bc72e35a6ae8e15e2f5bc91c4c1cebfc4c843c14957df1d4f1d2` |

Only sanitized aggregate results and evidence identities
belong in the public repository.

### Qualification Boundaries

This qualification establishes a representative performance
and resource baseline for the evaluated single-VM configuration.

The earlier functional qualification record remains unchanged.

The measurements do not establish:

- Maximum one-way transport throughput.
- Sustained production workload capacity.
- Long-term absence of resource leaks.
- Complete native telemetry on/off resource overhead.
- Managed file logging throughput under native network load.
- Worst-case latency or guaranteed recovery time.
- Concurrent multi-VM scalability.
- General enterprise application compatibility.
- Production readiness or release authorization.

The existing architecture can proceed to final integration
review without performance-driven production changes.

Further optimization should be justified by representative
developer workloads and explicit performance requirements.

## Security Dependency Requalification

The DHCP dependency was updated before final observability
integration to remediate GO-2026-6237 (GHSA-jp3c-6v3g-mpxv).

| Property | Qualified value |
| --- | --- |
| Source revision | `8080470354690be571ac7f6f7e2fc1612cfbd5f8` |
| Previous DHCP version | `v0.0.0-20240710054256-ddd8a41251c9` |
| Corrected DHCP version | `v0.0.0-20260719225207-c76316d4aa82` |
| Dependency integrity | Passed |
| Canonical local quality gates | All six passed |

The affected DHCP client package was absent from the Windows
host package dependency graph before the update.

The host uses DHCP server functionality through the existing
gvisor-tap-vsock integration.

The dependency update changed only go.mod and go.sum.
No additional module versions or production source files
were changed.

See the [Go vulnerability advisory](https://pkg.go.dev/vuln/GO-2026-6237)
for the affected package and corrected version.

### Native Security Regression

The checksum-verified acceptance archive contained the
corrected dependency version.

Archive SHA256:

`8d2baccdbf9cb92caa083c5e0588553df6792c0380f504f84e4fd3b95cf0aafa`

Native regression completed successfully on 2026-12-18.

| Acceptance area | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Windows regression | 9 | 0 | 1 |
| Guest network regression | 7 | 0 | 3 |
| Local UDP echo | 1 | 0 | 0 |

The targeted native regression confirmed:

- Successful DHCP address assignment.
- DHCP-provided default routing.
- Local HTTP gateway connectivity.
- Local DNS over UDP and TCP.
- Default guest system resolver operation.
- Bidirectional UDP echo payload verification.
- Controlled host shutdown.
- Independent exit code zero and closed log integrity.
- Valid console and managed file runtime lifecycle evidence.
- Successful guest forwarder service shutdown.

The previously qualified guest network test script was
unchanged between the functional acceptance revision and
the security requalification revision.

External network probes, transport recovery, and performance
benchmarks were not repeated during this targeted regression.

Earlier functional and performance results remain associated
with their original qualified source revisions.

Final hosted CI and pull request review remain separate
integration acceptance requirements.

## Final Observability Review Requalification

The complete observability integration was requalified
on 2026-12-20 after implementation of the pull request
review corrections.

### Qualification Record

| Property | Qualified value |
| --- | --- |
| Source revision | `c42c3edc0faf447943ab0bbb5146a286b60b7885` |
| Source tree state | Clean |
| Target | Windows amd64 |
| Go toolchain | Go 1.26.12 |
| Canonical local quality gates | All six passed |
| Local qualification duration | 475 seconds |
| Hosted CI | Passed |
| Review threads | 15 resolved, 0 remaining |

Hosted CI evidence:

- [Final implementation CI run](https://github.com/DaniDeer/hyperv-connect/actions/runs/50649950179)
- [Observability integration pull request](https://github.com/DaniDeer/hyperv-connect/pull/6)

Acceptance archive SHA256:

`56f0efaf91f6a76dc5fad11840e3881bc571380a21bc3df39a48acc6fdca77cd`

### Native Acceptance Environment

- Windows 11 Enterprise, build 26200, amd64.
- Windows PowerShell 5.1.26100.10248.
- Native Hyper-V host and managed NixOS guest.
- NixOS 26.05, Linux kernel 6.18.64, x86_64.
- Existing authorized host and guest acceptance profiles.
- Automated host and managed guest orchestration.

### Final Native Acceptance Results

| Acceptance area | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Windows regression | 9 | 0 | 1 |
| Final structured host evidence | 13 | 0 | 3 |
| Initial guest connectivity | 10 | 0 | 2 |
| Managed transport recovery | 3 | 0 | 0 |
| Recovered guest connectivity | 10 | 0 | 2 |
| Total | 45 | 0 | 8 |

The explicit skips match the acceptance contract.

Native Windows regression suites were executed before
runtime acceptance. External TCP authorization and policy
checks were exercised through the dedicated network probes.

The successful orchestration additionally confirmed:

- Complete initial TCP and UDP policy evidence.
- Bidirectional UDP transfer and observed idle expiration.
- UDP transfer after expiration using the same guest socket.
- Managed transport interruption and recovery.
- Successful recovered TCP and UDP forwarding.
- A fresh inactive UDP baseline before shutdown authorization.
- Correlation of the guest shutdown receipt with host metrics
  and the cancelled UDP flow in both logging sinks.
- Matching critical console and managed file lifecycle evidence.
- Successful independently observed host process exit.
- Final guest service state inactive, dead, and successful.

### UDP Transfer Observations

| Probe phase | Sent datagrams | Received datagrams | Sent bytes | Received bytes |
| --- | ---: | ---: | ---: | ---: |
| Initial | 4 | 4 | 132 | 492 |
| Recovered | 1 | 1 | 33 | 123 |
| Controlled shutdown | 1 | 1 | 33 | 123 |

The managed recovery observation was one second.

These values represent the controlled acceptance workload.
They are not sustained throughput or recovery latency
guarantees.

### Automation Execution History

An earlier execution of the same acceptance archive was
invalidated by premature operator checkpoint confirmation.

The initial UDP flow was cancelled before the required
idle expiration evidence was established.

The host was subsequently shut down with exit code zero.
The incomplete acceptance evidence was preserved.

A second run used fresh acceptance directories and the
same verified archive. All host-authorized synchronization
checkpoints and final evidence validations passed.

No implementation or configuration correction was required
between these executions.

### Qualification Boundaries

The final implementation revision passed all six canonical
local quality gates, hosted CI, and native functional
acceptance.

Blocked logging and watchdog failure paths were exercised
by dedicated regression tests. Native acceptance exercised
successful controlled shutdown, not an intentionally
forced watchdog process termination.

Earlier performance measurements remain associated with
their original source revisions. The complete performance
campaign was not repeated for the final review corrections.

Long-duration resource qualification, complete native
telemetry overhead comparison, concurrent multi-VM scaling,
and production workload capacity remain outside this
qualification.

Integration into the main branch remains a separate
repository operation.

## Runtime Lifecycle Hardening

### Objective

Resolve the unexpected gateway service termination and
late TCP callback accounting findings from the deep
repository review.

The work addresses
[issue #10](https://github.com/DaniDeer/hyperv-connect/issues/10).

### Development Baseline

| Property | Value |
| --- | --- |
| Development date | 2026-12-21 |
| Base source revision | `3ec330bc486871b24f46e3cad7f444a79528597b` |
| Development environment | Linux amd64 |
| Go version | Go 1.26.12 |
| Nix version | 2.36.0 |
| gVisor revision | `v0.0.0-20260924194411-c5fddb1390aa` |
| Dependency declarations | Unchanged |

The following implementation checks were executed on
the development working tree before final integration.

### Local Implementation Qualification

| Area | Result |
| --- | --- |
| Cause-aware runtime cancellation | Passed |
| Runtime service failure propagation | Passed |
| Runtime transport closure after service failure | Passed |
| Bounded transport failure diagnostics | Passed |
| Pending TCP callback ownership | Passed |
| Duplicate and saturated callback handling | Passed |
| Callback capacity recovery | Passed |
| Real gVisor callback contract | Passed |
| Delayed callback shutdown failure | Passed |
| Blocked completion shutdown failure | Passed |
| UDP dispatch ownership after runtime drain | Passed |
| Actual DNS service termination | Passed |
| Complete gateway race-enabled regression | Passed |
| Go formatting and imports | Passed |
| Native and Windows code qualification | Passed |

The qualification included repeated race-enabled tests:

- Twenty runtime lifecycle regression repetitions.
- Twenty service failure regression repetitions.
- Fifty TCP callback gate regression repetitions.
- Twenty real gVisor callback and blocked completion
  regression repetitions.
- Twenty UDP dispatch and actual DNS service failure
  regression repetitions.

The real gVisor callback qualification exercised packets
generated by independent client stacks, duplicate SYN
handling, upstream in-flight saturation, request completion,
and recovery of callback capacity.

A deliberately delayed callback prevented successful
runtime shutdown within the configured test budget.

A real DNS-over-TCP serving loop was interrupted while
the runtime remained active. The runtime observed service
failure cancellation and completed subsequent cleanup.

### Qualification Boundaries

The local results do not establish native Hyper-V
failure-injection qualification.

The tests cover accounting and bounded failure reporting,
not unconditional cancellation or successful cleanup of
every blocked upstream operation.

Complete propagation of individual service cleanup errors
remains outside this correction.

The pinned gVisor dispatch and completion behavior forms
part of the implementation contract.

The complete canonical local qualification passed all six
quality gates in 386 seconds.

Hosted CI, pull request review, and native acceptance
remain separate integration activities.

Previously recorded native and performance evidence
retains its original source identity.

## Runtime Resource Capacity Hardening

### Objective

Define and qualify configurable runtime resource admission,
internal service capacity, saturation behavior, and cleanup.

The work addresses
[issue #13](https://github.com/DaniDeer/hyperv-connect/issues/13).

### Development Baseline

| Property | Value |
| --- | --- |
| Development date | 2026-12-21 |
| Base source revision | `181010a` |
| Development environment | Linux amd64 |
| Go version | Go 1.26.12 |
| Nix version | 2.36.0 |
| gVisor revision | `v0.0.0-20260924194411-c5fddb1390aa` |
| Module version changes | None |

The development baseline includes the runtime lifecycle
accounting implementation merged through PR #16.

Module normalization removed six obsolete checksums after
replacing the upstream DHCP server dispatch.

The Go module declarations and Nix lock file remain
unchanged.

### Local Implementation Qualification

| Area | Result |
| --- | --- |
| Declarative resource configuration and validation | Passed |
| Default configuration compatibility | Passed |
| Host resource configuration propagation | Passed |
| Configurable TCP session admission | Passed |
| Configurable UDP flow admission | Passed |
| Independent TCP and UDP capacity recovery | Passed |
| Configurable TCP in-flight request limit | Passed |
| HTTP connection capacity | Passed |
| DNS TCP connection capacity | Passed |
| DNS UDP request admission and worker drain | Passed |
| Shared TCP and UDP DNS lookup capacity | Passed |
| Local DNS availability during external lookup saturation | Passed |
| DNS capacity recovery and lookup cancellation | Passed |
| Managed DHCP request admission | Passed |
| DHCP lease contract and address-pool exhaustion | Passed |
| Managed DHCP synchronous service drain | Passed |
| Combined saturated resource shutdown | Passed |
| Independent runtime reinitialization | Passed |
| Complete gateway race-enabled regression | Passed |
| Native and Windows code qualification | Passed |
| Security qualification after DHCP replacement | Passed |

### Repeated Integration Qualification

The shared DNS capacity regression passed five
race-enabled repetitions.

The regression exercised actual gateway DNS services
over independently connected virtual network stacks.

An admitted lookup over one transport exhausted the
shared lookup budget for the other transport.

Local gateway DNS resolution remained available.

Lookup capacity recovered after release and an active
lookup was canceled and drained during shutdown.

The configured TCP in-flight regression passed ten
race-enabled repetitions after correcting the test
logging fixture.

The regression used real gVisor TCP connection requests
and delayed delivery of a server handshake packet.

It verified upstream capacity rejection, successful
handshake completion, subsequent capacity recovery,
and independent active TCP session ownership.

The combined resource shutdown regression passed ten
race-enabled repetitions.

The runtime was shut down while external TCP and UDP
flows remained active and HTTP and DNS TCP connection
capacity was saturated.

Successful shutdown included forwarding handler drain,
internal service worker drain, network stack destruction,
and telemetry resource release.

The runtime did not cancel its parent context or create
additional native transport connections during shutdown.

### Qualification Boundaries

These results qualify application-level resource admission
and runtime ownership for the evaluated scenarios.

The permitted resource configuration maxima are not
validated maximum throughput or concurrency targets.

Long-duration memory and goroutine stability, upstream
network stack capacity, maximum configured resource
consumption, and deployment-specific overload behavior
require additional measurement.

Native Windows and Hyper-V acceptance must requalify
the lifecycle and resource capacity changes together.

Previously recorded native acceptance and performance
results retain their original source identity.

Concurrent multi-VM capacity and isolation remain outside
the current implementation scope.

The architectural resource contract is recorded in
[ADR-0010](adr/0010-runtime-resource-capacity.md).

## Native Lifecycle and Resource Capacity Requalification

The integrated lifecycle and resource capacity implementation
was evaluated on 2026-12-21.

The qualification covers the implementation associated with
[issue #10](https://github.com/DaniDeer/hyperv-connect/issues/10)
and [issue #13](https://github.com/DaniDeer/hyperv-connect/issues/13).

### Native Qualification Provenance

| Property | Value |
| --- | --- |
| Source revision | `7a3e3069ebf693f405c3e7ee0d888da1c1059f55` |
| Source state | Clean |
| Target | Windows amd64 |
| Go toolchain | Go 1.26.12 |
| Windows environment | Windows 11 Enterprise, build 26200 |
| PowerShell | 5.1.26100.10248 |
| Guest environment | NixOS 26.05, x86_64 |
| Guest kernel | Linux 6.18.64 |
| Local canonical implementation qualification | Passed |
| Hosted CI | Passed |

All native scenarios used the same verified acceptance
package and existing authorized network profiles.

### Standard Native Acceptance

The standard acceptance sequence used the existing host
configuration without an explicit resources section.

| Acceptance area | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Windows regression | 9 | 0 | 1 |
| Final structured host evidence | 13 | 0 | 3 |
| Initial guest connectivity | 10 | 0 | 2 |
| Managed transport recovery | 3 | 0 | 0 |
| Recovered guest connectivity | 10 | 0 | 2 |
| Total | 45 | 0 | 8 |

The explicit skips match the acceptance contract.

Both host and guest orchestration completed successfully.
The guest obtained the expected DHCP address and routes
and verified local services, native DNS, authorized
forwarding, policy rejection, and UDP idle recovery.

Managed transport recovery was observed within one second.

The final UDP shutdown flow was correlated in both logging
sinks. The host exited successfully and the managed guest
service stopped cleanly.

An earlier execution was invalidated by an incorrect
operator confirmation at the final guest checkpoint.
Its evidence was preserved, and the complete standard
sequence was repeated successfully without implementation
changes.

### Configured Native Resource Capacity

A separate configuration selected deliberately low
resource limits for controlled admission tests.

| Resource | Configured limit |
| --- | ---: |
| TCP active sessions | 1 |
| TCP in-flight requests | 2 |
| UDP active flows | 1 |
| HTTP connections | 1 |
| DNS TCP connections | 1 |
| DNS UDP requests | 1 |
| DNS concurrent lookups | 1 |

These settings are test limits rather than recommended
production capacity values.

The following native functional scenarios passed:

- Independent TCP and UDP admission.
- Additional TCP connection rejection at capacity.
- Additional UDP flow rejection at capacity.
- Continued operation of the admitted UDP flow.
- TCP capacity recovery after session completion.
- UDP capacity recovery after idle expiration.
- HTTP request admission after connection capacity release.
- DNS TCP admission after connection capacity release.
- Continued operation of an admitted DNS TCP connection.
- Local DNS UDP connectivity.

The controlled forwarding probes produced the following
metric changes after capturing the existing runtime baseline.

| Metric | TCP | UDP |
| --- | ---: | ---: |
| Additional requests | 3 | 3 |
| Additional capacity rejections | 1 | 1 |
| Additional successful TCP completions | 2 | Not applicable |
| Additional UDP idle expirations | Not applicable | 1 |

Both protocol rejections were confirmed by structured
host evidence with the capacity reason.

An initial HTTP readiness probe inadvertently inherited
the guest proxy environment. The direct local gateway
probe subsequently passed without changing the product,
guest networking, or proxy configuration.

The controlled probe results were evaluated relative to
the captured forwarding metric baseline.

Deterministic TCP in-flight, DNS UDP worker, and shared
DNS lookup saturation remain covered by the dedicated
integration regressions. The native probes do not
independently establish saturation of those three limits.

### Recovery with Occupied Forwarding Capacity

A managed transport interruption was performed while
both TCP and UDP resources were occupied.

Both forwarding flows from the interrupted runtime
completed with the cancelled outcome.

The gateway recovered within an observed two seconds.

The replacement runtime admitted new TCP and UDP flows,
confirming that forwarding capacity was available again.

The controlled recovery report recorded three passes and
no failures.

The recovery observations are functional measurements
rather than statistically qualified latency guarantees.

### Controlled Shutdown under Saturation

A focused native shutdown retest used the same verified
acceptance package and low resource limits.

Periodic UDP transfers preserved the admitted UDP flow
until transport shutdown.

| Shutdown observation | Result |
| --- | --- |
| TCP flow completion | Cancelled |
| UDP flow completion | Cancelled |
| Sent UDP datagrams | 5 |
| Received UDP datagrams | 5 |
| Final active TCP flows | 0 |
| Final active UDP flows | 0 |
| Matching critical logging evidence | Passed |
| Hash-bound independent host exit report | Passed |
| Host exit code | 0 |
| Guest service state | Inactive, dead, successful |
| Strict lifecycle evidence correlation | Failed |

The earlier manual shutdown attempt released all
forwarding resources, but its UDP flow expired before
the actual host shutdown.

The focused retest established simultaneous active TCP
and UDP cancellation and complete forwarding drain.

### Remaining Evidence Qualification

The strict lifecycle validator rejected process-scoped
dependency error diagnostics near transport termination.

The focused retest reproduced a sequence containing two
gvisor-tap-vsock dependency diagnostics immediately before
the runtime transport-ended event.

The existing evidence contract requires a matching
transport-ended event immediately after each individual
dependency diagnostic.

The host nevertheless completed runtime cleanup, emitted
matching critical evidence, and exited successfully.

The original dependency error causes remain unverified
because external diagnostic messages and attributes are
intentionally excluded from structured host logs.

No forwarding resource leak or unsuccessful host exit
was demonstrated by these executions.

The functional capacity and shutdown results are recorded
separately from the failed strict lifecycle evidence check.

The remaining diagnostic classification, evidence
correlation, and capacity acceptance automation work is
tracked by [issue #18](https://github.com/DaniDeer/hyperv-connect/issues/18).

The evidence validator was not weakened or modified to
accept these executions.

### Native Qualification Boundaries

The standard automated native acceptance passed completely.

The additional capacity scenarios established the observed
functional admission, resource recovery, and shutdown
behavior. Complete strict lifecycle evidence acceptance
under native forwarding saturation remains open.

The tested limits do not establish maximum supported
concurrency, sustained throughput, memory limits, or
deployment-specific workload capacity.

Native service failure injection, extended resource
measurement, enterprise DNS and VPN recovery, and
concurrent multi-VM operation remain separately scoped.

### Issue #18 Acceptance Tooling Follow-up

The current acceptance-tooling candidate classifies only
the pinned gvisor-v0.9.1 packet-read EOF/closed forms and
correlates them by category, runtime, severity, suppression
state, and a one-second absolute timestamp window. Regression
fixtures cover repeated and interleaved diagnostics while
continuing to reject unclassified and unrelated errors.

The shutdown handoff no longer requires copying a guest
receipt into the host console. The guest keeps its authorized
UDP DNS flow active with a 15-second probe interval; the host
requires a fresh post-baseline snapshot from the same runtime,
then the existing independent exit observer validates shutdown.
This changes acceptance tooling only and does not change
product runtime behavior.

At that checkpoint this candidate had not yet been qualified on
Windows/Hyper-V. The following update records the subsequent
automation work separately; it does not retroactively change the
native evidence or mark owner-operated qualification complete.

### Automated Capacity Acceptance Candidate

PR #19 extends the existing host and guest orchestrators with an
optional capacity mode. The normal native acceptance sequence
remains available without the low-limit resource configuration.
The capacity path automates the authorized forwarding and local
service probes, occupied-resource recovery, and dual-protocol
shutdown. Its regressions validate probe decisions, evidence
correlation, stale and wrong-runtime rejection, capacity
readmission, failure cleanup, and evidence preservation.

The host establishes a runtime-specific metric baseline before
the guest capacity phase. Guest timeout or connection failure is
only an observation: successful capacity rejection requires
matching `flow.rejected` events with the `capacity` reason and
protocol-specific metric deltas from that runtime. A periodic
snapshot must show TCP and UDP active simultaneously. The
recovery hold then requires a fresh snapshot immediately before
the original runtime's cancelled TCP and UDP flows, and verifies
new forwarding in the replacement runtime.

The shutdown hold keeps UDP alive with bounded DNS keepalives
while retaining TCP. The host requires new requests and a fresh
same-runtime snapshot with one active flow for each protocol
before the operator's single controlled Ctrl+C action. Both
structured log sinks must contain the correlated cancellations
and final zero-active metrics; the independent process exit
observer and clean guest service state remain required.

The capacity probe uses only the configured authorized external
TCP and UDP endpoints. HTTP and DNS connection checks use direct
local gateway sockets; local HTTP readiness uses `curl
--noproxy '*'`. It does not generate additional traffic to
enterprise endpoints or infer DNS UDP worker or shared lookup
saturation.

Local deterministic regression and hosted qualification do not
establish that these scenarios passed on native Windows/Hyper-V.
The owner must run the capacity commands in the acceptance
runbook with matching private host and guest profiles, preserve
the reports, and review exact runtime-correlated evidence before
accepting issue #18. No throughput, maximum-concurrency, or
long-duration capacity result is claimed.

### December 22, 2026 Native Diagnostic Classification Finding

The owner-operated Windows/Hyper-V capacity run passed guest
connectivity, forwarding, policy, UDP idle expiration, managed
recovery, synchronization, active TCP/UDP shutdown flow checks,
and guest cleanup. Recovery observation was one second, and the
independent host exit observer returned zero. Final strict
lifecycle evidence validation failed because two dependency
diagnostics lacked `diagnostic.category`; the evidence and its
failure are preserved unchanged.

Source inspection of the pinned gvisor-tap-vsock v0.9.1 shows
that `tap.Switch.Accept` wraps receive errors with
`cannot receive packets from ...`, while its stream and
non-stream readers wrap framing failures with either
`cannot read size from socket:` or `cannot read packet from
socket:`. The pinned Windows go-winio v0.6.4 Hvsock read path
can additionally expose a `read hvsock source->destination:`
`net.OpError` around its closed-socket error. The diagnostic
adapter now recognizes these exact wrapper forms for EOF and
closed transport, while continuing to emit only a fixed
category and to reject unrelated causes. It does not expose or
retain the dependency message or endpoints, and it does not
change runtime behavior or evidence-validator rules.

The December 22 owner-operated diagnostic then established a
second go-winio v0.6.4 shutdown form. `HvsockConn.Read` calls
`WSARecv`; its Windows errno is wrapped by
`os.NewSyscallError("wsarecv", errno)`, then by a `read hvsock`
`net.OpError`. In this host shutdown, the errno was
`WSAECONNABORTED`, with the observed Windows text
`An established connection was aborted by the software in your
host machine.` The classifier recognizes only this exact
`read hvsock ...: wsarecv:` terminal text and maps it to the
existing `transport_closed` category. This is a closed transport
outcome, not a new lifecycle success category. Other WSA text,
syscall names, framing errors, and malformed endpoint structure
remain unclassified.

`transport_closed` does not independently establish a successful
shutdown. Acceptance still requires the explicit host shutdown
request, a matching shutdown transport-end reason, same service
instance and runtime interval, and the existing diagnostic
correlation window. A regression now removes the shutdown
request from the evidence fixture and requires lifecycle
validation to reject it.

Regression coverage runs closed QEMU-framed streams through the
pinned gvisor `Switch.Accept` path, exercising both size-prefix
and packet-body EOF construction. It also exercises the
gvisor framing wrapper with the go-winio closed-socket
`net.OpError` shape and rejects an unrelated framed read error.
This verifies the sanitized category record locally; it does
not replace a new native Windows/Hyper-V acceptance run.
The December 22 run remains a failed strict evidence acceptance
under the source revision used for that run. This focused
correction has not been re-executed on native Windows/Hyper-V;
native acceptance after the correction remains unverified.

### Local and Hosted Qualification Boundary

The focused dependency diagnostic test was executed locally on
Linux AMD64 with the flake-provided Go 1.26.12 toolchain:

- `go test -mod=readonly -race -count=50 -timeout=180s ./internal/dependencylog` passed.
- `go test -mod=readonly -race -count=3 -timeout=180s ./...` passed.
- `go vet -mod=readonly ./...` passed.

Acceptance orchestration regressions were also run locally. The
guest orchestrator suite, including mixed-signal registration and
repeated-signal cleanup cases, passed 75 tests. Network probes,
network performance, and recovery suites passed 40, 7, and 13
tests respectively. These are local Linux tests, not native
Windows/Hyper-V acceptance.

The rootless Cloud container could evaluate the flake using
Nix portable 2.20.6, but could not execute the full local
`nix develop` workflow. Its `/nix/store` mount is unavailable:
Bubblewrap could not create the user map, Proot reported that
`ptrace` is not implemented, and the Nix devShell builder could
not resolve its absolute `/nix/store/.../bash` path. This is an
environment limitation, not a passing local canonical gate.
The hosted Canonical Quality Gate and native Windows AMD64,
Linux ARM64, and Nix Integration jobs provide those hosted
results; their final-head workflow is recorded in the PR.

Neither hosted Windows AMD64 tests nor this local Linux
qualification establishes Windows/Hyper-V networking. The
owner-operated native run that exposed the missing categories
still fails strict evidence validation and remains the preserved
historical result. A new owner-operated run is required after
the correction before native acceptance can be claimed.

### December 22, 2026 Capacity TCP Slot Synchronization Finding

The owner-operated standard Windows/Hyper-V acceptance passed on
source revision `8d62139a8d5886a0aa64e984f64b8edb1f2c4374` and
remains the successful standard result. The separate capacity
acceptance on that revision failed during initial connectivity
probes: the first authorized TCP connection succeeded, while the
next connection was rejected with `flow.rejected` reason
`capacity`. The transport then ended and the guest run failed.
This capacity attempt is not a passing native qualification.

Inspection of `internal/gateway/tcp_forwarder.go` and
`internal/session/manager.go` confirmed the release ordering. The
TCP connection handler logs `flow.closed` in a deferred action;
its session-release callback is another deferred action that runs
after the close event. Therefore a subsequent guest connection
can encounter the configured one-session limit after the close
log but before the host-side slot is released. The capacity limit
and production forwarding behavior are unchanged.

The initial acceptance-tooling correction introduced bounded
retries for refused authorized TCP connections. Subsequent
controlled review restricted these retries explicitly to
subsequent authorized TCP probes in the initial and recovered
capacity phases, with no more than eight attempts and a
ten-second deadline. Standard-mode probes and the first authorized
TCP probe remain single-attempt operations. A real successful
connection is required; other socket errors fail immediately.

Host validation distinguishes intentional saturation from
readmission retries using same-runtime saturation evidence and
exact metric deltas rather than relying exclusively on concurrent
flow completion ordering. A readmission retry cannot satisfy the
intentional saturation requirement.

Readmission requires successful connection and completion
evidence, followed by a fresh same-runtime periodic snapshot
with zero active TCP sessions and exact request and rejection
deltas. The inactive metric is evidence of observed flow state,
not an independent guarantee of session-slot ownership.
Policy rejection, recovery hold, and shutdown hold probes remain
single-attempt operations.

Deterministic regressions cover delayed release, bounded failure
when release does not occur, non-capacity socket errors, evidence
attribution, readmission, and the inactive release snapshot. These
checks qualify acceptance-tooling behavior only. The capacity
sequence must be run again on native Windows/Hyper-V before
capacity acceptance can be claimed. The successful standard
result and failed capacity evidence are both preserved.

### December 22, 2026 Recovery Hold Synchronization Finding

The owner-operated native standard acceptance passed on
source revision `63c04066d9855ed8a1034b99e461e7336b64e852`,
with source tree `99c85efbfc6e20f85158a85136302e60373ace1c`.

The subsequent capacity acceptance on the same revision
successfully exercised bounded TCP readmission retries,
TCP and UDP policy rejection, simultaneous forwarding
capacity rejection, TCP and UDP readmission, HTTP connection
capacity, DNS TCP connection capacity, and local DNS UDP
connectivity.

The original runtime recorded simultaneous active TCP and
UDP flows before managed transport interruption. Both flows
were cancelled and runtime cleanup completed. The guest
observed gateway interruption and recovery, with recovery
reported after one second.

Despite successful gateway recovery, the guest did not
advance to its recovered connectivity checks. The host
validator timed out while waiting for recovered TCP
completion and UDP flow evidence.

The original runtime's active-flow snapshot preceded
cancellation by approximately 7.8 seconds. The replacement
runtime recorded one active UDP flow, no TCP requests, and
35 sent datagrams when the owner subsequently stopped the
host. This evidence is consistent with the original guest
UDP hold continuing to send keepalives after transport
recovery.

Source inspection identified the guest orchestration gap.
After managed recovery, the orchestrator waited for the
original hold process to terminate. The recovery hold
depended on TCP EOF or socket failure to initiate completion.
A guest TCP socket that did not observe transport closure
could therefore leave the hold running while its UDP
socket remained usable after reconnection.

The capacity attempt failed strict native acceptance and
must not be treated as a completed qualification. During
operator cancellation, automatic guest service cleanup
also failed because non-interactive sudo required a
password. The owner subsequently stopped the guest service
manually and confirmed its inactive, dead, successful state.

The corrective acceptance-tooling changes introduce an
explicit release and acknowledgement barrier after verified
transport interruption and before service restart on the
successful managed recovery path. The acknowledgement is
written only after successful closure of both locally owned
hold sockets. The acknowledgement wait is bounded.

Deterministic regressions exercise missing TCP EOF, early
TCP EOF, successful socket release, failed socket closure,
missing or malformed acknowledgement, stale evidence,
failure restoration, and guest sequence ordering.

Production networking behavior, resource limits, host
evidence validation, dependency declarations, and CI
requirements remain unchanged.

The correction requires subsequent native standard and
capacity qualification. Local regression success alone
does not establish native Hyper-V acceptance.

### December 22, 2026 Hyper-V Socket Write Closure Finding

The owner-operated native standard and capacity acceptance
runs on source revision
`86f074c553612c908dd079d6e26a21c9d13715bd`
both reached their controlled shutdown checkpoints.

The capacity run confirmed the previously corrected recovery
hold synchronization. Recovered TCP connectivity and UDP DNS
transfers succeeded, and the host validated the corresponding
same-runtime forwarding evidence.

Both acceptance runs established simultaneous active TCP and
UDP shutdown flows. Runtime cleanup completed, the host
recorded its stopped event, and independent process observers
reported exit code zero.

However, both runs failed strict lifecycle evidence validation.
Each recorded an unclassified gvisor-tap-vsock error immediately
after the host shutdown request, followed by a classified
transport closure and the corresponding runtime end event.

A separate temporary diagnostic executable was built from an
isolated worktree without modifying the development branch.
With simultaneous active TCP and UDP flows, this executable
reproduced the previously unclassified diagnostic.

The sanitized error structure was a Hyper-V socket write
operation reporting a closed socket and the standard Go
closed-network-connection error.

Inspection of the pinned go-winio v0.6.4 and
gvisor-tap-vsock v0.9.1 sources confirmed the distinction
between transmit and receive diagnostic paths.
The receive path wraps its errors with packet-read context,
whereas the transmit path logs the returned error directly.

The corrective dependency logging change recognizes the
observed write closure shape as the existing `transport_closed`
category. It requires the expected operation, transport,
terminal error text, and structurally separated non-empty
endpoint strings. Endpoint identities are not emitted.

The existing receive classification and strict lifecycle
evidence validation remain unchanged. A classified closure
does not independently establish a successful shutdown.

The positive regression failed before implementation while
all nine negative cases passed. After implementation all ten
cases passed. The complete dependency logging race suite
also passed with 50 repetitions.

These regressions establish classifier behavior, not native
Windows/Hyper-V acceptance. Both original native runs remain
failed strict acceptance results. New native qualification
is required after the correction.

### December 23, 2026 Native Acceptance Synchronization Finding

Native standard acceptance was executed on source revision
`3bb496d94d2179d4640ddd8c71ff45a3963dc4c3`.

The corrected Hyper-V write closure classification passed
strict native host lifecycle evidence validation.

Initial and recovered networking, authorized protocol
probes, policy enforcement, managed transport recovery,
active shutdown flow correlation, structured logging
consistency, and independent host process exit passed
their corresponding host or guest checks.

However, the host timed out waiting for the guest
completion receipt. The guest shutdown probe subsequently
reported a timeout waiting for the held TCP and UDP flows
to close.

The precise socket-level termination condition that
remained unsatisfied was not established.

The complete native acceptance remains failed. The
successful host lifecycle validation is retained as a
partial native qualification result.

This finding, together with the preceding orchestration
and synchronization failures, motivates migration to
the proposed native acceptance CLI described in
[ADR-0011](adr/0011-native-acceptance-cli.md).

The migration must preserve the existing qualification
requirements and explicitly distinguish host-side flow
termination, guest transport loss observation, and
guest-owned resource release.

### Native Acceptance Receipt Codec Qualification

The HVC1 synchronization receipt codec was implemented
through deterministic RED/GREEN regression development.

| Qualification | Result |
| --- | --- |
| Deterministic receipt regressions | Passed |
| Race-enabled regression repetitions | 20 passed |
| Statement coverage | 97.1% |
| Parser fuzzing, 15 seconds | 785811 executions, passed |
| Encoder fuzzing, 15 seconds | 743234 executions, passed |

The bounded fuzzing sessions detected no failing inputs.

These results qualify the receipt codec and its tested
invariants. They are not exhaustive proofs of correctness,
performance benchmarks, or native Hyper-V acceptance.

Run correlation is independently qualified below.
Lifecycle integration and complete native acceptance
remain outstanding.

### Native Acceptance Run Identity and Receipt Correlation

Run identity generation and receipt correlation were
implemented through deterministic RED/GREEN regression
development.

All eight initially failing positive test cases passed
after implementation without changes to the prepared
regression tests.

| Qualification | Result |
| --- | --- |
| Deterministic RED/GREEN regression | Passed |
| Receipt and correlation race regressions | 20 repetitions passed |
| Combined native acceptance component regressions | 20 repetitions passed |
| Run identifier generation statement coverage | 100% |
| Run validation statement coverage | 100% |
| Completion correlation statement coverage | 100% |
| Combined receipt package statement coverage | 97.9% |
| Static analysis | Passed |
| Existing implementation and regression identity | Unchanged |

Negative regressions cover invalid entropy, invalid
receipts, unexpected receipt kinds, foreign run
identifiers, mismatched completion hashes, and
decreasing transfer counters.

The correlation component rejects inconsistent evidence
without exposing untrusted input in error messages.

Statement coverage does not constitute exhaustive
correctness or security verification.

These results qualify the isolated correlation component.
They do not establish end-to-end lifecycle integration,
authenticated evidence exchange, or native Hyper-V
acceptance.

### Native Host Acceptance Handler Qualification

The native host acceptance handler was implemented through
incremental RED/GREEN regression development.

| Focused development qualification | Result |
| --- | --- |
| Native host handler and CLI binding | Passed |
| Repeated race-enabled native binding regressions | Passed |
| Combined acceptance package statement coverage | 93.4% |
| Native CLI dependency binding statement coverage | 100% |
| Native static analysis | Passed |
| Built Linux executable static help | Passed |
| Built Linux executable unsuccessful host dispatch | Passed |
| Windows AMD64 cross-compilation | Passed |
| Windows static analysis | Passed |
| Native and Windows extended linting | Zero issues |

The qualification covers native regression execution, mode-specific
runtime evidence, exclusive report publication, process ownership,
shutdown coordination, and bounded operator communication.

The Linux executable dispatch observation establishes that the
native host handler is connected to the command entry point.
It does not establish native Windows execution.

Statement coverage represents the observed development regression
suite and does not constitute exhaustive correctness verification.

Complete canonical repository qualification is required for
milestone integration.

At this host qualification milestone, native guest execution,
offline verification, acceptance package integration, and actual
Windows and Hyper-V acceptance remained outstanding.

## Native Host and Guest Development Qualification

The native guest handler and its CLI integration were
development-qualified on 2026-12-29.

The qualification includes standard and capacity orchestration,
managed service lifecycle, classified gateway observations,
held-flow ownership, correlated shutdown, and exclusive
TAP evidence publication.

A subsequent cross-component review evaluated relevant boundary
contracts across the acceptance packages, with particular
attention to the previously implemented host components.

| Development qualification | Result |
| --- | --- |
| Native host and guest command binding | Passed |
| Independent RED and GREEN milestones | Passed |
| Supplementary boundary regressions | Passed |
| Repeated race-enabled boundary regressions | Passed |
| Complete race-enabled acceptance component suite | Passed |
| Combined acceptance statement coverage | 94.8% |
| Windows build compatibility | Passed |
| Native and Windows static analysis | Passed |
| Native and Windows extended linting | Passed |
| Protected component identity and repository integrity | Passed |

Coverage increased from 94.5% to 94.8% in the final
cross-component boundary supplement.

The additional regressions required no production code changes.

Statement coverage measures executed statements and is not
a proof of exhaustive behavioral correctness.

The qualification establishes development readiness of the
integrated native host and guest handlers. Windows compilation
does not establish native Windows runtime behavior.

At that milestone, independent offline verification,
acceptance packaging, complete behavioral equivalence, and
actual Windows and Hyper-V acceptance remained outstanding.

### December 29, 2026 Native Offline Integration Qualification

The native offline verification handler, all three CLI
bindings, and native acceptance packaging were subsequently
development-qualified.

Independent behavioral RED regressions were preserved
through implementation and supplementary boundary
qualification. A producer and consumer TAP description
mismatch identified during integration was corrected without
weakening the exact TAP contract.

| Development qualification | Result |
| --- | --- |
| Host and guest offline evidence verification | Passed |
| Native offline orchestration and CLI binding | Passed |
| Real Windows artifact checksum and build identity verification | Passed |
| Native Windows and Linux package contents | Passed |
| Packaged Linux CLI static help and profile validation | Passed |
| Positive standard offline verification through packaged CLI | Passed |
| Repeated positive standard offline verification | Passed |
| Seven integrated evidence rejection boundaries | Passed |
| Read-only evidence acquisition | Passed |
| Complete race-enabled acceptance component suite | Passed |
| Combined acceptance statement coverage | 95.0% |
| Windows build compatibility | Passed |
| Canonical code, infrastructure, and formatting checks | Passed |
| Protected identities and exact change scope | Passed |

The positive integration used actual Windows build artifacts
and the native Linux acceptance executable built from a
clean, isolated qualification source snapshot.

Host and guest runtime evidence came from independently
qualified synthetic test fixtures. No actual Windows or
Hyper-V acceptance run was performed by this integration.

The negative integration cases rejected:

- Incorrect expected source revision.
- Foreign guest run identity.
- Inconsistent guest completion counter.
- Missing host regression TAP report.
- Changed final host logging evidence.
- Noncanonical host acceptance TAP description.
- Mismatched acceptance mode.

Artifact and original evidence digests remained unchanged
before and after verification.

The qualification establishes the complete standard offline
implementation path. It does not establish a successful
actual standard or capacity acceptance run, a complete
positive capacity replay, or behavioral equivalence with
the legacy acceptance implementation.

### December 30, 2026 Guest DHCP Lifecycle Qualification

Preparation of the actual native system acceptance exposed
a lifecycle mismatch between the original guest preflight
and the existing declarative DHCP-based NixOS configuration.

The persistent interface existed without carrier, an IPv4
address, or a default route while the managed transport
was unavailable.

The guest service was independently confirmed to be cleanly
stopped before the corrected qualification.

The implementation separates dormant interface validation
from active network verification and accommodates DHCP
address loss and reacquisition during controlled recovery.

The existing NixOS configuration and production network
policies remain unchanged.

| Development qualification | Result |
| --- | --- |
| Independent startup DHCP RED regressions | Four expected failures |
| Independent recovery DHCP RED regressions | Five expected failures |
| Socket failure classification control regression | Passed |
| Unchanged original regressions after implementation | Passed |
| Supplementary startup and recovery boundaries | Passed |
| Repeated race-enabled DHCP regressions | 30 repetitions passed |
| Complete race-enabled acceptance component suite | Passed |
| Combined acceptance statement coverage | 95.0% |
| Windows regression compilation | Passed |
| Canonical native and Windows code qualification | Passed |
| Protected identities and exact change scope | Passed |

An additional native Linux observation verified an absent
source address independently of gateway HTTP socket
acquisition.

An unconfirmed source-address acquisition error remains
an operational failure, including when the address changes
between independent interface observation and socket
acquisition.

The corrected development qualification does not establish
a successful actual Windows and Hyper-V runtime acceptance.
Standard and capacity system acceptance remain outstanding.

### December 30, 2026 NixOS Executable Trust Qualification

During actual standard acceptance at revision `7ecad8d`,
the Windows host reached listener readiness while the
NixOS guest returned an unsuccessful execution result.

The guest evidence directory was not acquired and the
managed guest service remained stopped. Controlled host
cancellation completed without a remaining connector process.

Inspection established that the native `systemctl` path
traversed the root-owned `/nix/store` directory with sticky
`1775` permissions. The existing generic trust predicate
rejected this directory layout.

An independent regression reproduced the rejection using
the observed permission layout. The earlier NixOS fixture
had represented the store root with ordinary `0755`
permissions.

| Development qualification | Result |
| --- | --- |
| Independent positive RED regression | Failed as expected |
| Existing negative trust regressions | Passed |
| GREEN and supplementary boundary regressions | 11 passed |
| Repeated race-enabled regressions | 50 repetitions passed |
| Directory trust function coverage | 100.0% |
| Complete acceptance component qualification | Passed |
| Combined acceptance statement coverage | 95.0% |
| Windows regression compilation | Passed |
| Canonical code qualification | Passed |

The correction accepts the specific Nix store permission
layout without relaxing trust requirements for descendants,
unrelated directories, or executable files.

Development qualification establishes the corrected
filesystem trust behavior. Successful actual standard and
capacity system acceptance remain outstanding.

### December 30, 2026 Host Admission Retry Qualification

Actual standard acceptance at revision `c758c26` established
successful guest preflight, managed service startup, DHCP
configuration, gateway connectivity, DNS resolution,
authorized network transfers, policy rejection, and UDP
idle expiration.

The initial guest network report contained four completed
datagram exchanges, 132 sent bytes, and 492 received bytes.
These directional counters matched the corresponding host
shutdown metric observations.

The host then completed the first runtime cleanup and
published a listener waiting event, an unauthorized transport
rejection, and another listener waiting event. The host
acceptance execution subsequently failed.

Source inspection identified a mismatch between the
production listener loop and the acceptance lifecycle
observer. The observer rejected renewed waiting after a
transport rejection.

Independent behavioral regressions reproduced this
contract mismatch.

| Development qualification | Result |
| --- | --- |
| Independent RED regressions | 5 failed as expected |
| Negative RED control | Passed |
| GREEN and supplementary boundary regressions | 13 passed |
| Repeated race-enabled regressions | 50 repetitions passed |
| Admission lifecycle function coverage | 100.0% |
| Standard and capacity recovery regressions | Passed |
| Final capacity evidence regression | Passed |
| Combined acceptance statement coverage | 95.0% |
| Windows regression compilation | Passed |
| Canonical code qualification | Passed |

The correction recognizes qualified transport rejection and
renewed listener readiness without establishing a runtime
or relaxing VM authorization.

The origin of the rejected transport connection was not
established. Actual successful recovery and complete system
acceptance remain outstanding.

## Decision

Pending evaluation.

The final architecture decision will be recorded
in [ADRs](adr/README.md).
