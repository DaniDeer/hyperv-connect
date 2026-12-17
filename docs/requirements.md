# Requirements

## Objective

hyperv-connect aims to provide lightweight, transparent,
secure, and reliable network connectivity between Windows
hosts and Hyper-V Linux virtual machines.

The solution should support unmodified guest applications
across different network environments while minimizing
implementation complexity and administrative requirements.

The project is distribution-independent.

NixOS and the associated developer platform represent
an initial integration use case rather than a restriction
of the overall architecture.

The connector should provide a practical networking experience
for developers using Hyper-V Linux virtual machines.

Guest applications should use standard operating system
network interfaces and existing application authentication
mechanisms.

Network policies should be configurable by the user rather
than require a fixed access model.

The connector complements existing network infrastructure.
It does not replace enterprise firewalls, VPN clients,
authentication proxies, or organizational security systems.

## Requirement Classification

Requirements are classified using three priorities:

| Priority | Definition |
| --- | --- |
| Required | Necessary for the initial viable solution |
| Optional | Valuable but not required for initial delivery |
| Out of Scope | Excluded from the initial product scope |

The initial classifications are subject to refinement
during technology evaluation.

Required capabilities must be validated before the
architecture can be considered suitable for production.

A required capability does not imply a custom
implementation when an existing component can provide
the necessary functionality.

## Delivery and Qualification Scope

The requirement classifications describe the intended
product capabilities.

The initial project baseline establishes a maintained
and independently qualified implementation foundation.

It does not establish fulfillment of every required
product capability.

Development proceeds through separately qualified
implementation milestones.

The current implementation scope prioritizes secure,
reliable, and maintainable connectivity for one active
virtual machine.

Concurrent multi-VM operation remains a required product
capability but is deferred until the initial single-VM
implementation has been completed and qualified.

Architecture and resource ownership must preserve
the ability to extend the implementation to multiple
independent virtual machine runtimes.

Deferred requirements are not removed or reclassified
by milestone sequencing.

### Initial Project Baseline

The initial baseline covers:

- Explicit VM authorization.
- Isolated guest IPv4 networking.
- Protocol-specific network policies.
- Policy-controlled external TCP and UDP forwarding.
- Native host address resolution.
- DHCP-based guest configuration.
- Persistent guest TAP integration.
- Bounded flow admission and resource ownership.
- Controlled runtime shutdown and reconnection.
- Local diagnostics and forwarding observability.
- Reproducible builds and automated quality gates.
- Native Windows and Hyper-V acceptance.

### Enterprise Connectivity

Access to authorized internal enterprise services
is a core product requirement.

Internet access through an application proxy alone
does not establish sufficient enterprise connectivity.

The consuming developer platform must be able to
configure approved DNS infrastructure and authorized
native application destinations.

Authorizing connectivity in hyperv-connect does not
replace organizational approval or existing host and
network access controls.

Guest-managed enterprise DNS configuration remains
subject to explicit downstream integration and acceptance.

## Functional Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| FR-01 | Transparent networking for unmodified guest applications | Required |
| FR-02 | Native guest TCP/IP socket compatibility | Required |
| FR-03 | Authorized outbound network connectivity | Required |
| FR-04 | Reliable DNS resolution | Required |
| FR-05 | Host-guest network connectivity | Required |
| FR-06 | Compatibility with Ethernet environments | Required |
| FR-07 | Compatibility with Wi-Fi environments | Required |
| FR-08 | Compatibility with authorized VPN environments | Required |
| FR-09 | Multiple concurrent virtual machines | Required |
| FR-10 | Independent network state per virtual machine | Required |
| FR-11 | Controlled inbound connectivity for development services | Optional |
| FR-12 | Host-guest file sharing | Optional |
| FR-13 | Standalone guest operation without host integration | Required |
| FR-14 | Distribution-independent Linux integration | Required |
| FR-15 | Declarative host connectivity configuration | Required |
| FR-16 | Reusable named network policy profiles | Required |
| FR-17 | Independent VM-to-policy assignments | Required |
| FR-18 | Explicitly configurable restrictive and permissive connectivity profiles | Required |
| FR-19 | Automatic guest network configuration | Required |
| FR-20 | Operation without connector-specific application configuration | Required |

Transparent networking means that applications should
be able to use standard operating system networking
interfaces without requiring application-specific
connector integration.

Transparency does not imply unrestricted network access
or exemption from existing network security policies.

## Protocol and Connectivity Requirements

### Network and Transport Protocols

| ID | Protocol | Priority |
| --- | --- | --- |
| PR-01 | IPv4 | Required |
| PR-02 | TCP | Required |
| PR-03 | UDP | Required |
| PR-04 | ICMP | Required |
| PR-05 | ARP for IPv4 Ethernet networks | Required when applicable |
| PR-06 | IPv6 | Optional |
| PR-07 | IPv6 Neighbor Discovery | Optional |
| PR-08 | DHCP | Optional |
| PR-09 | Multicast | Optional |
| PR-10 | Broadcast | Optional |
| PR-11 | IPsec and ESP forwarding | Out of Scope |
| PR-12 | GRE forwarding | Out of Scope |
| PR-13 | VLAN trunking | Out of Scope |

The architecture should prefer native operating system
network interfaces and existing networking components
over custom protocol implementations.

Protocol requirements must be interpreted within the
authorized network connectivity model.

Support for a protocol does not imply that every external
destination or protocol use must be permitted.

### Application Protocol Compatibility

| ID | Protocol or capability | Priority |
| --- | --- | --- |
| AP-01 | HTTP and HTTPS | Required |
| AP-02 | TLS | Required |
| AP-03 | SSH | Required |
| AP-04 | Git network operations | Required |
| AP-05 | DNS over UDP | Required |
| AP-06 | DNS over TCP | Required |
| AP-07 | WebSockets | Required |
| AP-08 | gRPC | Required |
| AP-09 | QUIC | Required |
| AP-10 | HTTP/3 | Required |
| AP-11 | HTTP proxy compatibility | Required |
| AP-12 | HTTPS proxy and CONNECT compatibility | Required |
| AP-13 | SOCKS proxy compatibility | Optional |
| AP-14 | DNS over HTTPS | Optional |
| AP-15 | DNS over TLS | Optional |
| AP-16 | Multicast DNS | Optional |

Application protocol compatibility should primarily be
achieved through transparent transport support.

The project should avoid implementing application-specific
protocol proxies unless required by the selected architecture.

Encrypted application traffic should remain encrypted
between the intended communication endpoints.

The connector should not introduce TLS interception.

Existing organizational proxy and inspection requirements
remain applicable.

QUIC and HTTP/3 compatibility depend on UDP connectivity,
datagram handling, path MTU behavior, and network policy.

Where organizational policy prohibits QUIC or HTTP/3,
the connector must respect that restriction.

### Transport Behavior

| ID | Capability | Priority |
| --- | --- | --- |
| TB-01 | Bidirectional TCP streaming | Required |
| TB-02 | TCP half-close handling | Required |
| TB-03 | TCP connection termination | Required |
| TB-04 | Concurrent TCP sessions | Required |
| TB-05 | TCP flow control and backpressure | Required |
| TB-06 | UDP datagram boundary preservation | Required |
| TB-07 | UDP response association | Required |
| TB-08 | Concurrent UDP communication flows | Required |
| TB-09 | UDP flow expiration | Required |
| TB-10 | Protocol-appropriate resource limits | Required |
| TB-11 | MTU compatibility | Required |
| TB-12 | Path MTU Discovery compatibility | Required |
| TB-13 | IP fragmentation handling | Required where applicable |
| TB-14 | TCP and UDP port forwarding | Optional |
| TB-15 | IPv6 dual-stack communication | Optional |

TCP and UDP have different transport semantics.

UDP must not be treated as a connection-oriented byte
stream.

UDP resource management should use appropriate flow
association, expiration, and datagram limits.

Support for application protocols using UDP must be
validated separately from TCP streaming behavior.

### DNS Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| DNS-01 | Native guest resolver compatibility | Required |
| DNS-02 | Resolution through authorized DNS infrastructure | Required |
| DNS-03 | UDP and TCP DNS support | Required |
| DNS-04 | Corporate DNS namespace compatibility | Required where applicable |
| DNS-05 | Split DNS compatibility | Required where applicable |
| DNS-06 | Recovery after DNS configuration changes | Required |
| DNS-07 | DNS response size and truncation handling | Required |
| DNS-08 | Local service discovery | Optional |
| DNS-09 | Encrypted DNS transport | Optional |
| DNS-10 | Native host address resolution | Required |
| DNS-11 | Per-profile DNS resolution configuration | Required |
| DNS-12 | Bounded concurrent DNS requests | Required |
| DNS-13 | DNS lookup timeout and cancellation | Required |
| DNS-14 | Support for additional DNS record types | Required where applicable |

DNS resolution must respect existing organizational
network and DNS policies.

Internal and external DNS namespaces must not be exposed
to unauthorized resolvers.

Native host address resolution should reuse the resolver
configuration of the Windows operating system.

The connector should not require hardcoded corporate DNS
servers or duplicate host-specific DNS routing configuration
when native host resolution can satisfy the requirements.

Address resolution, general DNS message forwarding, split
DNS behavior, and support for additional record types are
distinct capabilities and must be evaluated separately.

## Network Policy Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| NP-01 | Declarative network policy configuration | Required |
| NP-02 | Reusable named policy profiles | Required |
| NP-03 | Explicit VM-to-policy assignments | Required |
| NP-04 | Independent TCP and UDP policy evaluation | Required |
| NP-05 | IPv4 address and CIDR destination matching | Required |
| NP-06 | Individual destination ports and inclusive port ranges | Required |
| NP-07 | Explicit allow and deny rules | Required |
| NP-08 | Explicit default allow and default deny actions | Required |
| NP-09 | Deny precedence for conflicting rules | Required |
| NP-10 | Default-deny behavior for unspecified policies | Required |
| NP-11 | Explicitly configurable native host DNS resolution | Required |
| NP-12 | Configuration validation before runtime activation | Required |
| NP-13 | IPv6 destination policy support | Optional |
| NP-14 | Domain-based destination policies | Optional |
| NP-15 | Configuration reload without host process restart | Optional |

The connector must support different connectivity profiles
for different virtual machines.

A restrictive profile may permit only selected destinations
and protocols.

An explicitly permissive profile may permit general network
connectivity while retaining configured exclusions and
applicable host and network restrictions.

Connector policies do not override existing operating system,
VPN, proxy, or organizational network access controls.

Policy support and protocol forwarding support must be
validated independently.

For example, implementing UDP policy evaluation does not
establish that UDP forwarding is available.

The configuration format should remain simple, declarative,
and independent of individual Linux distributions.

## Security and Compliance Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| SEC-01 | Authorized host-guest communication | Required |
| SEC-02 | Reliable virtual machine identity validation | Required |
| SEC-03 | Rejection of unauthorized virtual machines | Required |
| SEC-04 | Isolation between virtual machines | Required |
| SEC-05 | Secure default configuration | Required |
| SEC-06 | Least-privilege operation | Required |
| SEC-07 | Compliance with host network policies | Required |
| SEC-08 | Compliance with organizational security policies | Required |
| SEC-09 | Controlled external network access | Required |
| SEC-10 | Protocol and destination policy enforcement | Required |
| SEC-11 | Protection of credentials and secrets | Required |
| SEC-12 | Bounded connection and flow resources | Required |
| SEC-13 | Fail-closed behavior on authorization failure | Required |
| SEC-14 | Fail-closed behavior on incomplete runtime cleanup | Required |
| SEC-15 | Security-relevant event logging | Required |
| SEC-16 | Centralized policy distribution | Optional |

The connector must respect existing host firewall restrictions,
VPN restrictions, organizational proxy requirements,
network segmentation, and other applicable security controls.

Connector policies define the access permitted by the
configured connector instance.

They are not a replacement for existing host or organizational
network security policies.

Explicit VM authorization and secure default configuration
remain mandatory, including when a permissive network policy
is deliberately configured.

Network access remains subject to the restrictions imposed
by the underlying host and network environment.

Successful connectivity alone does not demonstrate
organizational policy compliance.

The connector is not responsible for implementing a complete
enterprise security or centralized policy management platform.

## Network Environment Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| NE-01 | Operation in Ethernet environments | Required |
| NE-02 | Operation in Wi-Fi environments | Required |
| NE-03 | Operation with authorized host VPN connectivity | Required |
| NE-04 | Recovery after host network changes | Required |
| NE-05 | Recovery after VPN connection changes | Required |
| NE-06 | Support for authorized proxy infrastructure | Required |
| NE-07 | Operation without external connectivity | Required |
| NE-08 | IPv4 and IPv6 dual-stack host environments | Optional |

The architecture must not assume that direct internet
connectivity is available.

Network environments may require explicit proxies,
restricted destinations, internal DNS infrastructure,
or organization-specific access policies.

The solution must preserve local guest operation when
external connectivity is unavailable.

## Developer Platform Integration

| ID | Requirement | Priority |
| --- | --- | --- |
| DP-01 | Compatibility with standard Linux networking tools | Required |
| DP-02 | Compatibility with Docker container networking | Required |
| DP-03 | Compatibility with Git | Required |
| DP-04 | Compatibility with language package managers | Required |
| DP-05 | Compatibility with development toolchains | Required |
| DP-06 | Compatibility with HTTP and HTTPS proxies | Required |
| DP-07 | Compatibility with CNTLM or equivalent proxy tools | Required where applicable |
| DP-08 | Declarative guest configuration | Required |
| DP-09 | Reproducible component builds | Required |
| DP-10 | NixOS integration | Required |
| DP-11 | Integration with additional Linux distributions | Required |
| DP-12 | Development server access from the host | Optional |
| DP-13 | Optional host-guest file sharing | Optional |
| DP-14 | Compatibility with Kubernetes development environments | Optional |

The connector should remain independent of individual
development languages and application frameworks.

The NixOS integration should support declarative installation,
configuration, and service management.

Distribution-specific integration should be separated
from the core connectivity implementation.

Applications and containers should use the guest networking
environment without requiring connector-specific modifications.

## Operational Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| OP-01 | Administrator-free daily operation after initial setup | Required |
| OP-02 | Automatic host-guest reconnection | Required |
| OP-03 | Recovery after transport interruption | Required |
| OP-04 | Recovery after host process restart | Required |
| OP-05 | Recovery after guest process restart | Required |
| OP-06 | Recovery after operating system restarts | Required |
| OP-07 | Recovery after host network changes | Required |
| OP-08 | Recovery after VPN changes | Required |
| OP-09 | Controlled host process shutdown | Required |
| OP-10 | Controlled guest connector shutdown | Required |
| OP-11 | Bounded runtime cleanup | Required |
| OP-12 | Persistent or declaratively restored guest networking | Required |
| OP-13 | Diagnostic and operational logging | Required |
| OP-14 | Reproducible installation and configuration | Required |
| OP-15 | Documented installation prerequisites | Required |
| OP-16 | Windows service integration | Optional |
| OP-17 | Centralized deployment and configuration | Optional |
| OP-18 | Automatic component updates | Optional |
| OP-19 | Reusable regression and acceptance test procedures | Required |
| OP-20 | Documented operating system and dependency compatibility baseline | Required |
| OP-21 | Machine-readable acceptance test results | Required |
| OP-22 | Compatibility validation after relevant component updates | Required |

Automatic recovery does not require existing TCP sessions
or UDP flow associations to survive transport interruption.

The initial requirement is that networking becomes usable
again without manual network reconfiguration.

Applications may need to establish new connections after
transport recovery.

## Performance and Resource Requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| PF-01 | Bounded per-connection memory consumption | Required |
| PF-02 | Bounded concurrent TCP connections | Required |
| PF-03 | Bounded concurrent UDP flows | Required |
| PF-04 | Configurable resource limits | Required |
| PF-05 | Reliable cancellation of active transfers | Required |
| PF-06 | Reliable cancellation of pending connection creation | Required |
| PF-07 | Bounded runtime initialization and cleanup | Required |
| PF-08 | Stable resource consumption across reconnections | Required |
| PF-09 | Sustained bidirectional throughput | Required |
| PF-10 | Concurrent application and container workloads | Required |
| PF-11 | Predictable behavior under resource exhaustion | Required |
| PF-12 | Minimal idle CPU and memory consumption | Required |
| PF-13 | Configurable bandwidth limits | Optional |

Quantitative performance targets have not yet been defined.

Throughput, latency, CPU consumption, memory consumption,
connection capacity, and recovery duration must be evaluated
using representative developer workloads.

Experimental resource limits and individual timing
observations are not production performance requirements.

## Architecture Constraints

The selected architecture should:

- Prefer native operating system capabilities.
- Reuse established networking components.
- Minimize implementation complexity.
- Minimize external dependencies.
- Avoid custom kernel drivers.
- Avoid custom network stack implementations.
- Keep platform-specific functionality isolated.
- Separate network transport from access policy.
- Separate core networking from distribution integration.
- Preserve independent virtual machine lifecycles.
- Support reproducible builds and configuration.
- Respect existing host and organizational security controls.

The architecture must not be selected solely because
an experimental implementation has already been developed.

Alternative approaches should be evaluated against the
same functional, security, and operational requirements.

## Non-Goals

The initial project scope does not include:

- Replacing organizational VPN infrastructure.
- Bypassing host firewall or organizational security policies.
- Granting network access that overrides existing host or
  organizational restrictions.
- Replacing enterprise firewall or network security platforms.
- Implementing centralized security policy management.
- Implementing application-specific authentication mechanisms
  when existing applications or proxy tools provide them.
- Implementing a universal network router.
- Implementing a custom VPN protocol.
- Developing a custom kernel-level network driver.
- Developing a complete custom TCP/IP stack.
- Intercepting or decrypting application TLS traffic.
- Providing arbitrary Layer 2 network extension.
- Guaranteeing survival of established TCP sessions across
  transport interruptions.
- Supporting hypervisors other than Hyper-V.

Additional capabilities may be evaluated separately
if they become necessary for supported use cases.

## Architecture Acceptance Criteria

Before selecting the production architecture, the
technology evaluation must establish:

- Feasibility of transparent guest networking.
- Compatibility with required TCP and UDP communication.
- Compatibility with required application protocols.
- Reliable and policy-compliant DNS resolution.
- Authorized external connectivity.
- Effective virtual machine authorization and isolation.
- Compliance with host and organizational network policies.
- Compatibility with representative development workloads.
- Compatibility with Docker container networking.
- Declarative guest installation and configuration.
- Administrator-free daily operation after initial setup.
- Reliable reconnection after transport interruption.
- Recovery after network and operating system changes.
- Predictable resource consumption and bounded cleanup.
- Acceptable implementation complexity and dependencies.

The selected architecture must be supported by documented
evaluation evidence.

Significant architecture decisions must be recorded in
[ADRs](adr/README.md).

## Requirements Status

The requirements defined in this document represent
the intended product capabilities of hyperv-connect.

They do not describe the current implementation status
or establish production readiness.

Refer to the [Architecture](architecture.md) for
implemented contracts and current limitations.

Validation results are recorded in the
[Technology Evaluation](evaluation.md).

Implementation and evaluation progress are tracked in the
[Roadmap](roadmap.md).

Requirement priorities may be refined as additional
technical and operational evidence becomes available.
