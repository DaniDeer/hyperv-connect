# Architecture

## Objective

Provide transparent network connectivity and optional host-guest
integration for Hyper-V Linux virtual machines with minimal
complexity and dependencies.

The architecture should support standard Linux applications
across Ethernet, Wi-Fi, and authorized VPN environments.

The core implementation should remain independent of
individual Linux distributions and application frameworks.

## Requirements

Functional, protocol, security, operational, and performance
requirements are maintained in the dedicated
[Requirements](requirements.md) document.

Architecture candidates must be evaluated against these
requirements before a production architecture is selected.

## Design Principles

- Evaluate before implementing.
- Prefer native operating system capabilities.
- Reuse existing components before developing alternatives.
- Minimize dependencies and implementation complexity.
- Avoid custom kernel drivers and network stacks.
- Prefer generic transport mechanisms over application-specific
  protocol implementations.
- Keep platform-specific functionality isolated.
- Separate network transport from access policy.
- Separate core networking from distribution integration.
- Preserve independent virtual machine lifecycles.
- Support reproducible builds and declarative configuration.
- Use secure defaults and least privilege.
- Respect existing host and organizational security policies.

## System Boundaries

| Component | Responsibility |
| --- | --- |
| Windows host | Native host networking and operating system integration |
| Linux guest | Native application networking and application configuration |
| Connector | Transparent host-guest connectivity |
| VM authorization | Explicit authorization of guest connections |
| Network policy | User-configurable permitted connector connectivity |
| External network | Existing routing, firewall, VPN, proxy, and DNS infrastructure |
| Distribution integration | Installation, configuration, and service management |

Host-guest communication must be authenticated and authorized.

Virtual machines must be isolated from one another.

The connector must respect existing host and organizational
security policies.

External network infrastructure remains outside the
responsibility of hyperv-connect.

## Conceptual Architecture

The conceptual architecture separates application networking,
host-guest transport, connectivity processing, access policy,
and external network infrastructure.

```mermaid
flowchart TD
    A["Linux applications"]
    B["Native Linux networking"]
    C["Guest integration"]
    D["Host-guest transport"]
    E["Host connectivity processing"]
    F["Access policy"]
    G["Authorized external connectivity"]
    H["Existing network and proxy infrastructure"]

    A <--> B
    B <--> C
    C <--> D
    D <--> E
    E <--> F
    F <--> G
    G <--> H
```

This conceptual model does not prescribe a specific
transport mechanism or networking implementation.

Architecture candidates may combine these responsibilities
where doing so reduces implementation complexity without
compromising security or isolation.

## Architecture Candidates

### Native Hyper-V networking

Native Hyper-V networking represents the preferred baseline
where existing operating system capabilities can satisfy
the project requirements.

Evaluation considerations include:

- Native virtual network interfaces.
- External, internal, and private virtual switches.
- Host-side network address translation.
- Compatibility with host routing and firewall policies.
- Compatibility with Ethernet, Wi-Fi, and VPN environments.
- Administrative requirements.
- Virtual machine isolation.

Native networking should remain preferred when it can
provide reliable and authorized connectivity with lower
implementation complexity.

### Application-level proxy integration

Application-level proxy integration may provide connectivity
for applications supporting existing proxy protocols.

Evaluation considerations include:

- HTTP and HTTPS proxy compatibility.
- SOCKS proxy compatibility.
- Application configuration requirements.
- Compatibility with organizational proxy infrastructure.
- Supported transport and application protocols.
- Limitations for applications without proxy support.

Application-level proxies may complement the selected
architecture but must be evaluated against the transparent
networking requirements.

### Hyper-V socket-based userspace networking

Hyper-V socket-based userspace networking provides an
alternative host-guest transport independent of conventional
guest-to-host IP routing for the transport itself.

Evaluation considerations include:

- Native guest network interfaces.
- Existing userspace networking components.
- Virtual machine identity validation.
- Independent network runtimes.
- Controlled destination and protocol access.
- TCP and UDP transport compatibility.
- Resource consumption and lifecycle management.
- Authorized external connectivity.
- Administrative and operational requirements.

The current controlled connectivity experiment evaluates
this architecture candidate using existing Hyper-V socket
and gVisor components.

The experimental results do not establish that the approach
is permitted or suitable in every network environment.

### Additional candidates

Other existing networking technologies may be evaluated
when they satisfy the project requirements with lower
complexity or fewer dependencies.

Candidate selection should be based on documented
evaluation evidence rather than implementation investment.

## Experimental Architecture

The current architecture candidate selectively integrates
existing networking components with native Windows networking.

The implementation has demonstrated isolated networking,
policy-controlled external IPv4 TCP forwarding, native host
address resolution, and automatic guest IPv4 configuration.

The architecture remains experimental.

### Experimental Data Path

```mermaid
flowchart TD
    subgraph Guest["Linux guest"]
        A["Native Linux applications"]
        B["Linux TCP/IP stack"]
        C["Persistent TAP interface"]
        D["gvforwarder"]

        A <--> B
        B <--> C
        C <--> D
    end

    E["Hyper-V socket transport"]

    subgraph Host["Windows host"]
        F["VM authorization"]
        P["Declarative VM and policy configuration"]

        subgraph Runtime["Independent network runtime"]
            G["gVisor IPv4 gateway"]
            H["Network policy"]
            I["TCP session manager"]
            J["Bidirectional streaming relay"]
            K["Internal network services"]
        end

        L["Native TCP transport"]
        M["Native host resolver"]

        P --> F
        P --> H
        F <--> G
        G <--> H
        G <--> K
        H <--> I
        I <--> J
        J <--> L
        K <--> M
    end

    N["Existing host and network infrastructure"]

    D <--> E
    E <--> F
    L <--> N
    M <--> N
```

The connector reuses existing TCP/IP implementations rather
than introducing a custom network stack or kernel driver.

### Guest Integration

The guest exposes a native Linux TAP interface to standard
Linux networking and applications.

The existing gvforwarder implementation transports Ethernet
frames through Hyper-V sockets.

The optional TAP persistence patch allows the interface
configuration to survive transport interruption.

Nix packaging provides a reproducible build of the patched
guest connector.

Automatic guest IPv4 configuration through DHCP has been
validated in the controlled connectivity experiment.

NixOS is the initial distribution integration target.
The core connectivity implementation remains independent
of individual Linux distributions.

#### Declarative Guest Networking

The reusable NixOS module provides declarative persistent
TAP provisioning using systemd-networkd.

The operating system manages:

- Persistent TAP interface creation.
- Interface identity, MAC address, and MTU.
- Native DHCP configuration.
- Routing and DNS configuration.
- Network configuration recovery following carrier changes.

Stage 10.1 validated this integration in a real Hyper-V
guest using a signed incremental offline system update.

The guest forwarder operates in preconfigured TAP mode
without performing independent interface configuration
or DHCP client management.

See [ADR 0005](adr/0005-systemd-networkd-guest-integration.md)
for the networking backend decision.

#### Managed Guest Lifecycle

Stage 10.2 introduces an optional systemd service for
declarative guest forwarder process management.

The managed service remains disabled by default.
Existing manual operation remains supported.

The integration separates three lifecycle responsibilities:

| Component | Responsibility |
| --- | --- |
| systemd-networkd | Network provisioning and configuration recovery |
| systemd | Process startup, supervision, restart, and shutdown |
| gvforwarder | Ethernet transport, TAP attachment, and transport reconnection |

The managed service does not introduce an additional
long-running process supervisor.

#### Guest Lifecycle Architecture

```mermaid
flowchart TD
    A["Declarative NixOS configuration"]

    subgraph Guest["Linux guest"]
        B["systemd-networkd"]
        C["systemd service"]
        D["Read-only TAP readiness helper"]
        E["Persistent TAP interface"]
        F["gvforwarder"]
        G["Native Linux networking"]
    end

    H["Authorized Windows host connector"]

    A --> B
    A --> C
    B --> E
    B --> G
    C --> D
    D -.->|Validate properties| E
    D -->|Ready| F
    C -.->|Supervise process| F
    G <--> E
    E <--> F
    F <--> H
```

The readiness helper validates the configured TAP
interface before the forwarder process starts.

Validation includes interface type, persistence,
single-queue configuration, ownership, MAC address,
MTU, and administrative state.

Neither carrier nor DHCP configuration is required
for service startup.

The service does not depend on network-online.target.

Transport interruption is handled by the existing
forwarder reconnection mechanism.

Unexpected process termination is handled by systemd
using a configurable restart delay.

Network configuration changes remain the responsibility
of systemd-networkd.

Service shutdown does not explicitly remove or
reconfigure the persistent TAP interface.

The service uses restricted Linux capabilities and
prevents additional privilege acquisition.

A running service indicates process availability,
not established transport connectivity.

Manual and managed forwarder operation must not
run concurrently on the same TAP interface.

The current implementation has passed automated
configuration evaluation and isolated helper tests.
Integrated Hyper-V runtime acceptance remains pending.

See [ADR 0006](adr/0006-managed-guest-forwarder-lifecycle.md)
for the managed lifecycle decision and its limitations.

### Host Integration

The Windows host coordinates existing networking components
using Go.

Host-side responsibilities include:

- Hyper-V socket connection acceptance.
- Explicit VM identity validation.
- Declarative network configuration loading.
- VM-to-policy assignment.
- Independent network runtime initialization.
- Generic IPv4 gateway processing.
- Protocol and destination policy evaluation.
- Native TCP connection establishment.
- Bidirectional streaming relay.
- Internal network service management.
- Runtime cancellation and controlled cleanup.

External TCP forwarding requires explicit experimental
activation. Audit mode remains the default.

### Network Policy

The declarative configuration separates virtual machine
authorization from network policy.

Named network profiles define independent TCP and UDP
default actions, destination rules, and DNS resolver settings.

Virtual machines are assigned to individual named profiles.

Policies support IPv4 addresses, CIDR prefixes, individual
ports, inclusive port ranges, and explicit allow or deny rules.

Deny rules take precedence over conflicting allow rules.

Unspecified policies default to denying forwarded traffic.

Explicitly configured permissive profiles are supported
without requiring individual destination allowlisting.

The configured policy limits connectivity through the
connector. It does not override restrictions imposed by
the underlying host or network environment.

UDP policy evaluation is implemented independently of
TCP policy evaluation.

External UDP forwarding is not yet integrated.

### Native Host Connectivity

The external TCP data path uses native Windows TCP sockets
through an independent transport implementation.

The destination policy is evaluated before endpoint creation
and before external connection establishment.

The generic IPv4 gateway does not require individual virtual
address registration for each external destination.

The relay processes TCP streams incrementally and supports
bidirectional transfer and TCP half-close.

Application protocols remain the responsibility of the
communicating applications.

The connector does not implement application authentication,
TLS interception, or protocol-specific proxy mechanisms.

### DNS Integration

The internal DNS service provides local gateway records
and optionally integrates native host address resolution.

The guest communicates with the DNS service over UDP or TCP.

The host uses the native operating system resolver for
supported address lookups.

The DNS implementation provides:

- Per-profile resolver configuration.
- IPv4 and IPv6 address lookup interfaces.
- Bounded concurrent external lookups.
- Lookup deadlines and runtime context cancellation.
- UDP response truncation.
- EDNS0 response size handling.

The implementation is an address-resolution gateway,
not a complete recursive DNS server or transparent
general-purpose DNS message forwarder.

Native host IPv4 resolution has been validated.

Positive native AAAA resolution, broader record support,
split DNS behavior, and recovery after resolver changes
require additional validation.

### Runtime Isolation

Each authorized VM transport receives an independent
network runtime.

The runtime owns:

- Its transport context.
- Its virtual network switch.
- Its gVisor network stack.
- Its internal network services.
- Its TCP session manager.
- Its admitted TCP handlers.

The Hyper-V listener, compiled configuration, and transport
provider remain associated with the Windows host process.

Multiple VM assignments are supported by the configuration.

The current experimental implementation processes one
authorized VM transport connection at a time.

Concurrent multi-VM operation remains unimplemented.

### Context Hierarchy

```mermaid
flowchart TD
    A["Host process context"]
    B["VM runtime context"]
    C["TCP session contexts"]
    D["DNS lookup contexts"]
    E["Internal service lifecycle"]

    A --> B
    B --> C
    B --> D
    B --> E
```

Transport disconnection cancels the affected runtime.

Controlled host interruption cancels the host process
context and its derived runtime contexts.

Cleanup retains an independent bounded shutdown context.

### Runtime Shutdown

The runtime stops new handler admission and cancels its
context before executing the ordered cleanup operations:

1. Close the transport connection.
2. Stop internal network services.
3. Drain admitted TCP handlers.
4. Drain registered service workers.
5. Destroy the network stack.

The shutdown coordinator applies a shared time budget.

Incomplete runtime cleanup is treated as fatal rather
than allowing unsafe runtime replacement.

Successful cleanup and independent runtime recovery have
been demonstrated in the real Hyper-V environment.

The current implementation does not guarantee bounded
cleanup under every possible failure condition.

### Protocol Support

| Capability | Experimental status |
| --- | --- |
| IPv4 networking | Validated |
| ARP | Validated within the virtual network |
| DHCP | Automatic guest IPv4 configuration validated |
| TCP | Internal and authorized external connectivity validated |
| UDP | Internal communication and external transport component tests |
| ICMP | Internal communication validated |
| DNS over UDP | Local and native host address resolution validated |
| DNS over TCP | Local and native host address resolution validated |
| TCP streaming relay | Validated |
| Concurrent TCP sessions | Eight sessions validated in isolated runtime tests |
| External UDP forwarding | Not integrated |
| QUIC and HTTP/3 | Integrated validation pending |
| IPv6 packet forwarding | Not implemented |
| Native AAAA resolution | Component tests only |
| Path MTU Discovery | Not comprehensively evaluated |

TCP and UDP require different transport handling and
resource management.

Successful TCP relay validation does not establish
external UDP or QUIC compatibility.

### External UDP Design Direction

The evaluated UDP transport component uses an independent
native UDP socket for each flow.

Native operating system socket handling is preferred over
custom shared-socket response demultiplexing.

The component design separates UDP datagram semantics,
flow association, expiration, and cancellation from TCP
stream processing.

Before runtime integration, UDP must be evaluated against
the existing requirements for resource limits, independent
response association, peer validation, cancellation,
datagram boundaries, MTU behavior, and policy enforcement.

The evaluated component does not establish a final
production UDP architecture.

### Security Boundaries

The connector provides explicit VM authorization,
configurable network policies, secure defaults, bounded
runtime resources, and controlled resource ownership.

The connector does not replace existing host or network
security mechanisms.

External network infrastructure remains outside the
responsibility of hyperv-connect.

The availability of a native host network connection
does not establish that its use is organizationally authorized.

Successful connectivity and organizational policy compliance
must be evaluated independently.

### Canonical Guest Package Toolchain

Hyper-V Connect owns the default build toolchain of its
canonical guest forwarder package.

The public flake package and exported NixOS module
select the same canonical package for each supported
system architecture.

Development and package compilation use the existing
pinned Go security input.

Consumers may explicitly override the package through
the public NixOS module option.

Managed forwarder operation requires enabled guest
integration. Contradictory configurations are rejected
through an explicit module assertion.

See [ADR 0007](adr/0007-canonical-guest-package-toolchain.md)
for the package architecture decision.

### Compatibility and Regression

The experiment maintains four complementary validation levels:

- Unit tests.
- Component integration tests.
- Windows host integration tests.
- Real Hyper-V end-to-end acceptance tests.

Reusable acceptance scripts produce machine-readable
test reports.

The validated operating systems and dependency versions
are recorded in the
[compatibility baseline](https://github.com/DaniDeer/hyperv-connect/blob/main/experiments/controlled-connectivity/tests/acceptance/COMPATIBILITY.md).

The declarative NixOS integration additionally provides
four reproducible flake checks:

| Check | Validation scope | Checks |
| --- | --- | --- |
| Guest network evaluation | Declarative network configuration | 30 |
| Guest forwarder CLI | Packaged executable behavior | 22 |
| TAP readiness | Isolated sysfs fixture validation | 27 |
| Guest service evaluation | Declarative systemd configuration | 36 |
| Total | Automated Nix integration validation | 115 |

All 115 checks passed locally on x86_64-linux
for the previous integration baseline.

The subsequent architecture consolidation and package
toolchain remediation established the following baseline:

| Check | Validation scope | Checks |
| --- | --- | --- |
| Guest network evaluation | Declarative network configuration | 30 |
| Guest forwarder CLI | Executable behavior and embedded compiler | 23 |
| TAP readiness | Isolated sysfs fixture validation | 27 |
| Guest service evaluation | Service and package contracts | 40 |
| Total | Automated Nix integration validation | 120 |

All 120 checks passed locally on x86_64-linux.

The additional checks cover:

- Rejection of managed forwarder operation without guest integration.
- Canonical package identity.
- Package identity under customized configuration.
- Explicit package override compatibility.
- Embedded Go compiler version.

The canonical guest forwarder was built successfully
using Go 1.26.11.

Binary vulnerability assessment reported no known
vulnerabilities at the time of validation.

Downstream platform integration and real Hyper-V runtime
acceptance remain pending for this package revision.

Flake evaluation additionally covers aarch64-linux.
Native ARM execution remains unvalidated.

The checks are integrated into the Nix integration
CI workflow.

Fixture-based readiness validation does not establish
the actual behavior of kernel TAP interfaces.

Configuration evaluation does not establish successful
systemd service execution.

Component and CI tests do not replace real Hyper-V
acceptance following relevant operating system or
dependency changes.

### Network Identity and DNS Policy

Guest interface identity remains declaratively configurable.

Consuming platforms must assign appropriate MAC addresses
to individual machines, ensuring uniqueness within the
applicable network domain.

The planned DNS architecture supports two equally
supported operating modes:

- Host-managed DNS using native host resolution.
- Guest-managed DNS using explicitly configured DNS servers.

Enterprise DNS server selection belongs to the consuming
platform rather than the generic connectivity component.

Guest-managed DNS requires an authorized and validated
network transport to the selected DNS servers.

The required DNS transport and configuration interfaces
remain subject to further implementation and acceptance.

### Known Limitations

- External UDP forwarding is not integrated.
- QUIC and HTTP/3 compatibility remain unvalidated.
- IPv6 packet forwarding is not implemented.
- Broader DNS protocol support remains open.
- Concurrent multi-VM operation is not implemented.
- Pending TCP endpoint creation cannot be canceled directly
  through the current gVisor forwarder API.
- Late-starting gVisor forwarder handlers are not fully
  accounted for by runtime admission tracking.
- Integrated cancellation during blocked gVisor writes
  remains unvalidated.
- Complete propagation of internal service shutdown errors
  remains open.
- Host-level failure injection for incomplete runtime
  cleanup remains unvalidated.
- Cancellation callback completion before runtime shutdown
  is not fully bounded.
- Windows Service Control integration remains open.
- Automatic managed forwarder startup after guest operating
  system restarts remains unvalidated.
- Managed service execution with restricted capabilities
  remains unvalidated under Hyper-V.
- Real kernel TAP readiness attributes and single-queue
  attachment exclusivity remain subject to runtime acceptance.
- TAP readiness validation does not guarantee continued
  interface availability during transport reconnects.
- Bounded recovery from indefinitely blocked transport
  operations is not guaranteed.
- Recovery after network and VPN changes remains unvalidated.
- Authentication proxy continuity during managed service
  recovery remains unvalidated.
- Docker daemon and running container network compatibility
  remain unvalidated.
- Compatibility beyond the evaluated developer workloads
  remains open.
- Sustained throughput and resource consumption have not
  been comprehensively benchmarked.
- Administrator-free daily operation has not been fully
  validated across the intended deployment environments.

Experimental resource limits and individual timing
observations are not production architecture guarantees.

## Architecture Evaluation

Architecture candidates should be compared using the
following criteria:

| Criterion | Evaluation focus |
| --- | --- |
| Functional coverage | Required connectivity and protocol support |
| Transparency | Compatibility with unmodified applications |
| Security | Authorization, isolation, and access policy |
| Compliance | Preservation of organizational security controls |
| Reliability | Reconnection and recovery behavior |
| Lifecycle | Bounded initialization and resource cleanup |
| Compatibility | Linux distributions, Docker, and development tools |
| Administration | Installation and daily operation requirements |
| Performance | Throughput, latency, CPU, and memory consumption |
| Complexity | Implementation size and maintenance requirements |
| Dependencies | Reuse, stability, and upstream maintenance |
| Operability | Diagnostics, deployment, and configuration |

Requirements classified as required must be addressed
before a candidate can be considered production-ready.

Where an existing technology satisfies the requirements,
it should be preferred over a more complex custom solution.

See [Technology Evaluation](evaluation.md) for documented
evaluation results.

## Architecture Status

The Hyper-V socket-based userspace networking approach
is the preferred candidate for continued development
and feasibility evaluation.

The candidate has demonstrated transparent IPv4 networking,
authorized external TCP forwarding, native host address
resolution, automatic guest network configuration,
transport recovery, and controlled runtime shutdown.

Existing gVisor components and native operating system
networking provide a viable basis for these validated
capabilities.

Declarative guest networking has been validated through
native operating system network management and signed
incremental offline deployment.

Managed guest forwarder process supervision is implemented
and validated through automated configuration evaluation
and isolated readiness tests.

The managed lifecycle implementation remains subject
to integrated Hyper-V runtime acceptance.

Remaining protocol, application, lifecycle, multi-VM,
operational, and compatibility requirements must still
be evaluated.

The current experimental implementation is not a
production-ready architecture.

Significant architecture decisions are recorded in
[ADRs](adr/README.md).

Evaluation and implementation progress are tracked in the
[Roadmap](roadmap.md).
