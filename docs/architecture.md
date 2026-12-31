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

The completed networking research established this
architecture as the selected implementation baseline
using existing Hyper-V socket and gVisor components.

The experimental results do not establish that the approach
is permitted or suitable in every network environment.

### Additional candidates

Other existing networking technologies may be evaluated
when they satisfy the project requirements with lower
complexity or fewer dependencies.

Candidate selection should be based on documented
evaluation evidence rather than implementation investment.

## Implemented Architecture

The selected implementation selectively integrates existing
networking components with native Windows networking.

The architecture supports isolated IPv4 networking,
policy-controlled external TCP and UDP forwarding,
native host address resolution, automatic guest IPv4
configuration, and managed runtime lifecycle.

The project transition and observability integration are merged
and qualified on `main` for the acceptance scope recorded below.

### Implemented Data Path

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
            I["TCP and UDP flow admission"]
            J["Stream and datagram relays"]
            K["Internal network services"]
        end

        L["Native TCP and UDP transport"]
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
configuration evaluation and isolated helper tests. Native
Hyper-V acceptance for the transitioned implementation is
recorded in the final observability requalification in
[Technology Evaluation](evaluation.md).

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
- Native TCP and UDP connection establishment.
- Bidirectional streaming and datagram relays.
- Internal network service management.
- Runtime cancellation and controlled cleanup.

External TCP and UDP forwarding require explicit
activation of the external forwarding mode.

Audit mode remains the default.

### Package Responsibilities

The root Go module contains the host application
and its internal implementation packages.

| Package | Responsibility |
| --- | --- |
| cmd/host | Windows host composition root and VM connection handling |
| internal/config | Declarative configuration loading and compilation |
| internal/policy | Protocol-specific destination policy evaluation |
| internal/gateway | VM runtime and networking component integration |
| internal/transport | Native transport connections |
| internal/externalrelay | Policy-controlled external relay operations |
| internal/relay | Stream and datagram relay processing |
| internal/session | Bounded session admission and tracking |
| internal/lifecycle | Runtime cancellation and shutdown coordination |
| internal/dnsproxy | DNS address resolution |
| internal/echo | Controlled connectivity test services |
| internal/audit | Rate-limited structured audit events |
| internal/observability | Managed logging, diagnostic identity, metrics, and tracing |
| internal/dependencylog | Controlled external dependency diagnostic adapters |
| internal/testutil | Shared test fixtures and helpers |

The host composition root owns application-level
configuration and transport acceptance.

The gateway composes independent networking,
policy, lifecycle, transport, and telemetry components.

Network policy remains independent of specific
transport connection implementations.

Relay processing does not own application-level
configuration or provider lifecycle.

Platform-specific host behavior remains isolated
from the portable internal networking components.

Test helper packages are not production runtime
components.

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

Both protocols are integrated into the gateway runtime.

Admission requires an authorized destination, an applicable
forwarding mode, an available session slot, and a valid
runtime lifecycle.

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
- Configurable shared TCP and UDP external lookup capacity.
- Independent DNS TCP connection limits.
- Bounded DNS UDP request worker admission.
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
- Its protocol-specific session managers.
- Its compiled resource settings and service admission state.
- Its admitted TCP and UDP handlers.
- Its pending TCP callback registrations.
- Its synchronous forwarding dispatch operations.
- Its local telemetry provider and flow instrumentation.
- Its protocol-specific rate-limited audit loggers.

The Hyper-V listener, compiled configuration, and transport
provider remain associated with the Windows host process.

Multiple VM assignments are supported by the configuration.

The current host implementation processes one
authorized VM transport connection at a time.

Concurrent multi-VM operation remains unimplemented.

### Context Hierarchy

```mermaid
flowchart TD
    A["Host process context"]
    B["VM runtime context"]
    C["TCP and UDP flow contexts"]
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

Runtime cancellation preserves its first established cause.

Unexpected internal HTTP, UDP, DNS, or DHCP service worker
termination cancels the affected runtime and is reported
through bounded service failure diagnostics.

The transport termination category for an observed runtime
service failure is `service_failed`.

Individual service request and response errors do not
terminate the runtime.

### Forwarder Lifecycle Accounting

TCP callback ownership is registered before asynchronous
dispatch through the upstream gVisor TCP forwarder.

Pending request accounting remains bounded by the existing
upstream in-flight limit.

Request completion releases pending request capacity, but
runtime ownership continues until callback cleanup finishes.

Duplicate SYN packets and upstream capacity rejections do
not create additional runtime callback ownership.

Dispatch and request completion are synchronized against
the pinned upstream forwarder contract.

Endpoint creation and relay processing execute outside
this synchronization lock.

A blocked upstream request completion can delay subsequent
dispatch while the synchronization lock is held.

The complete synchronous UDP dispatch operation also
holds runtime ownership independently of any asynchronous
UDP flow worker it starts.

Unmatched forwarding traffic is not passed to the upstream
forwarders after runtime admission stops.

See [ADR-0009](adr/0009-runtime-lifecycle-accounting.md)
for the architecture decision and dependency contract.

### Runtime Shutdown

The runtime stops new handler admission and cancels its
context before executing the ordered cleanup operations:

1. Close the transport connection.
2. Stop internal network services.
3. Drain pending TCP callbacks, synchronous forwarding
   dispatch operations, and admitted TCP and UDP handlers.
4. Drain registered service workers.
5. Destroy the network stack.

The shutdown coordinator applies a shared time budget.

After successful network cleanup, the runtime releases
its local telemetry resources, including configured final
metric collection.

Incomplete network runtime cleanup is treated as fatal
rather than allowing unsafe runtime replacement.

Telemetry cleanup failures are reported separately.

Successful cleanup and independent runtime recovery have
been demonstrated in the real Hyper-V environment.

The network shutdown coordinator reports incomplete cleanup
when admitted work cannot finish within its time budget.

A pending upstream TCP endpoint creation or blocked callback
completion may prevent successful shutdown.

Incomplete cleanup is fatal and does not permit runtime reuse.

The current implementation does not guarantee bounded
graceful cleanup under every possible failure condition.

### Protocol Support

| Capability | Implementation and qualification status |
| --- | --- |
| IPv4 networking | Implemented and research-qualified |
| ARP | Validated within the virtual network |
| DHCP | Automatic guest IPv4 configuration validated |
| TCP | Internal and authorized external connectivity validated |
| UDP | Internal and authorized external unicast connectivity validated |
| ICMP | Internal communication validated |
| DNS over UDP | Local and native host address resolution validated |
| DNS over TCP | Local and native host address resolution validated |
| TCP streaming relay | Implemented and validated |
| Concurrent TCP sessions | Eight sessions validated in isolated runtime tests |
| External UDP forwarding | Implemented and native research-qualified |
| UDP flow expiration | Implemented and native research-qualified |
| UDP tuple recovery | Implemented and native research-qualified |
| QUIC and HTTP/3 | Integrated validation pending |
| IPv6 packet forwarding | Not implemented |
| Native AAAA resolution | Component tests only |
| Path MTU Discovery | Not comprehensively evaluated |

TCP and UDP use separate transport handling and
resource management.

Successful UDP forwarding does not establish support
for every UDP-based application protocol.

### External UDP Architecture

External UDP forwarding uses an independent native host
UDP socket for each admitted flow.

The gateway evaluates the protocol-specific destination
policy before creating an external connection.

Broadcast and multicast traffic remain outside the
external UDP unicast forwarding contract.

The UDP data path separates:

- Gateway endpoint creation.
- Flow admission and resource accounting.
- Native host datagram transport.
- Bidirectional datagram relay.
- Datagram and byte accounting.
- Idle expiration.
- Runtime cancellation and endpoint cleanup.

Datagram boundaries are preserved by the relay.

Native operating system socket handling is preferred
over custom shared-socket response demultiplexing.

An expired flow releases its resources and permits
subsequent admission for the same guest network tuple.

### Flow Resource Policies

| Property | TCP | UDP |
| --- | --- | --- |
| Default active sessions or flows per runtime | 8 | 32 |
| Configurable active capacity | 1-128 | 1-512 |
| External idle timeout | 5 minutes | 60 seconds |
| Transport semantics | Byte stream | Datagram |
| External forwarding mode | Explicit activation | Explicit activation |

TCP pending request capacity is independently configurable
with a default of 32 and a permitted range of 1-256.

Admission limits apply independently to each runtime and
do not modify destination authorization.

Runtime cancellation applies to all admitted protocol
handlers.

### Internal Service Resource Policies

| Resource | Default | Permitted range |
| --- | ---: | ---: |
| HTTP connections | 16 | 1-128 |
| DNS TCP connections | 16 | 1-128 |
| DNS UDP request workers | 32 | 1-256 |
| Shared external DNS lookups | 32 | 1-128 |
| DHCP request processing | Sequential | Fixed |

HTTP and DNS TCP listeners acquire capacity before
application-level connection acceptance.

DNS UDP processing drops datagrams when its worker
capacity is exhausted.

External lookups share one admission budget across
TCP and UDP. Excess lookups receive SERVFAIL while local
gateway records remain independent of lookup capacity.

The managed DHCP service processes supported requests
sequentially and retains independent runtime-local
address-pool ownership.

All configurable resource limits are validated before
runtime acquisition.

The supported configuration ranges are not qualified
maximum workload recommendations.

The application-level limits do not bound all underlying
gVisor or operating system resources.

See [ADR-0010](adr/0010-runtime-resource-capacity.md)
for the complete resource and saturation contract.

The external UDP research checkpoint demonstrated
authorized datagram transfer, policy rejection, flow
expiration, byte and datagram accounting, and subsequent
tuple recovery in the native Hyper-V environment.

Native acceptance for the transitioned implementation is
recorded at source revision `c42c3edc0faf447943ab0bbb5146a286b60b7885`
and tree `cc4802d7527fe02c30c690420457b97c41d1e605`. See the
[final requalification record](https://danideer.github.io/hyperv-connect/evaluation/#final-observability-review-requalification)
for the exact environment and scope.

### Observability Architecture

Observability is a cross-cutting architectural concern.
The implementation combines shared structured logging,
rate-limited network audit events, OpenTelemetry metrics,
and optional tracing instrumentation.

The host composition root owns the process-wide logging
resources. Each authorized VM runtime owns its network
resources and local telemetry lifecycle.

Application components consume the standard Go slog API
through explicitly supplied dependencies.

The logging lifecycle decision is documented in
[ADR-0008](adr/0008-shared-host-logging-lifecycle.md).

#### Component Architecture

```mermaid
flowchart TD
    C["Declarative YAML configuration"] --> H["Host composition root"]
    H --> L["Process-owned go-logx logger"]
    H --> D["Dependency diagnostic adapters"]
    H --> R["Authorized VM runtime"]

    subgraph Gateway["Runtime-owned components"]
        R --> S["Network services"]
        R --> F["TCP / UDP forwarding"]
        F --> A["Rate-limited audit"]
        F --> O["Flow instrumentation"]
        O --> M["Local metric provider"]
        M --> P["Metric snapshots"]
        O --> T["Trace instrumentation"]
    end

    S --> L
    R --> L
    A --> L
    P --> L
    D --> L

    L --> CON["JSON console"]
    L --> FILE["go-filesink"]
    FILE --> DISK["Managed log files"]

    H --> ERR["Independent stderr diagnostics"]
```

The arrows represent component relationships and diagnostic
information flow rather than independent sink ownership.

The host integrates go-logx v0.1.0 through the managed
logging adapter in internal/observability.

File handling is provided transitively by go-filesink
v0.3.0. The application does not implement its own file
rotation, buffering, compression, or retention backend.

Runtime loggers derive their attributes from the host
logger without independently creating logging sinks.

The observability package does not independently create
network listeners or configure network exporters.

#### Declarative Logging Configuration

Logging configuration belongs to the telemetry section of
the declarative host configuration.

The following example enables both logging outputs and
local metric snapshots:

```yaml
telemetry:
  logging:
    console:
      enabled: true
      level: info
    file:
      path: hyperv-connect.jsonl
      level: info
  metrics:
    output: local
    interval: 10s
    onShutdown: true
```

The supported configuration contracts are:

| Setting | Default | Contract |
| --- | --- | --- |
| logging.console.enabled | true | Enable JSON console output on stderr |
| logging.console.level | info | Independent console severity threshold |
| logging.file | omitted | Optional managed file output |
| logging.file.path | none | Non-empty path with an existing parent directory |
| logging.file.level | info | Independent file severity threshold |
| metrics.output | none | none or local |
| metrics.interval | omitted | Zero or between five seconds and one hour |
| metrics.onShutdown | false | Enable final local metric collection |

Supported logging levels are debug, info, warn, and error.

At least one logging output must remain enabled.
Local metric output requires an INFO-enabled output and
either periodic collection or final shutdown collection.

The default console-only configuration does not acquire
file logging resources.

Configured file acquisition failures prevent host startup.

The qualified default go-logx file policy is used without
application-specific policy overrides.

Logging thresholds control diagnostic visibility, not
network authorization, policy enforcement, or metric
instrumentation.

#### Diagnostic Identity

Structured host and runtime events carry identity attributes
according to their ownership scope.

| Attribute | Scope | Meaning |
| --- | --- | --- |
| service.name | Process | Constant service name hyperv-connect |
| service.instance.id | Process | Random 128-bit process instance identity |
| vm.id | Authorized VM | Opaque process-scoped VM reference |
| runtime.id | Runtime | Increasing runtime identifier within the process |
| component | Component | Diagnostic component category |
| protocol | Protocol | Bounded protocol category where applicable |

The VM diagnostic reference is generated using a
process-owned random HMAC key and a truncated
128-bit HMAC result.

The original Hyper-V VM identifier is not used as a
diagnostic attribute.

A reconnect within one host process preserves the VM
reference but receives a new runtime identifier.

Diagnostic identities are not authorization credentials.
The original VM identifier remains necessary for internal
network policy selection.

VM references are not intended to provide stable identity
correlation between host process restarts.

#### Structured Event Contracts

Application events use stable names and typed attributes.

| Event family | Responsibility |
| --- | --- |
| host.* | Process operation and final outcome |
| vm.* | VM connection and admission |
| runtime.* | Runtime operation, cleanup, and shutdown |
| network.* | Gateway initialization |
| service.* | Internal network service lifecycle |
| flow.* | Forwarding admission and completion |
| metrics.snapshot | Configured local metric collection |
| dependency.diagnostic | Controlled dependency diagnostics |
| logging.diagnostics | Independent historical delivery diagnostics |

Expected interruptions, cancellation, and idle expiration
are distinguished from unexpected lifecycle failures.

Ordinary lifecycle and audit evidence requires a logging
output that accepts the corresponding event severity.

Service request diagnostics use DEBUG-level events.
Network payloads are not required for these diagnostics.

The same forwarding mode representation is used by TCP
and UDP completion events.

#### Dependency Diagnostic Boundary

External logging integrations are isolated in the
internal/dependencylog package.

| Dependency | Adaptation |
| --- | --- |
| net/http | Explicit per-server error logger |
| Logrus | Controlled diagnostic delivery adapter |
| gVisor | Controlled diagnostic emitter |
| OpenTelemetry | Controlled internal logger and error handler |

Logrus remains an upstream networking dependency rather
than becoming the first-party application logging API.

Process-global diagnostic adapters are installed at the
host composition boundary before starting network runtimes.

The installation is process-owned and is not intended
to support repeated global reconfiguration or restoration.

HTTP servers receive explicit diagnostic loggers through
their server configuration.

Dependency adapters preserve bounded diagnostic categories
and severity information rather than forwarding arbitrary
dependency messages or structured fields.

For the pinned gvisor-tap-vsock v0.9.1 Logrus adapter,
only the exact `Switch.Accept` packet-read wrappers ending
in `EOF` or Go's `use of closed network connection` text
are labeled `transport_eof` or `transport_closed`.
The adapter inspects the upstream message in memory, emits
only the fixed category, and never forwards or retains the
message or endpoint. All other errors remain unclassified.
Native evidence accepts a classified diagnostic only
when it is within one second of a matching interrupted
transport end for the active runtime (including concurrent
log ordering); unknown, suppressed, or unrelated errors
remain failures. This is a narrow acceptance compatibility
rule, not a general claim that dependency errors are safe.

Rate limiting applies independently to the controlled
dependency diagnostic reporters. Suppression accounting
is included in subsequently admitted diagnostic events.

Dependency diagnostic suppression is separate from network
audit suppression. A rate-limited diagnostic stream is
not a complete record of all dependency logging calls.

#### Diagnostic Privacy

```mermaid
flowchart LR
    subgraph Inputs["Diagnostic sources"]
        APP["First-party components"]
        DEP["Third-party libraries"]
        VM["VM identity"]
        CLI["CLI and configuration"]
    end

    APP --> A["Typed, bounded attributes"]
    DEP --> B["Controlled diagnostic adapters"]
    VM --> C["Process-scoped opaque reference"]
    CLI --> D["Bounded failure categories"]

    A --> L["Shared structured logging"]
    B --> L
    C --> L
    D --> L

    L --> OUT["Console and file outputs"]
```

Normal operational diagnostics must not serialize:

- Packet and application payloads.
- Internal destination addresses and enterprise hostnames.
- Raw Hyper-V VM identifiers.
- Credentials or configuration contents.
- Arbitrary dependency logging messages and fields.
- Unfiltered errors containing sensitive values.

CLI argument parsing suppresses raw parser error output.
Invalid arguments produce a bounded process failure
category and exit code 2.

Explicit help requests return the static usage description.

These boundaries apply to controlled application and
dependency diagnostic paths. They do not establish a
general-purpose redaction mechanism for arbitrary future
logging calls, runtime panic output, or operating system
diagnostics.

#### Metrics

Forwarding instrumentation records:

- Incoming forwarding requests.
- Rejections classified by bounded reasons.
- Active and completed flows.
- Flow duration.
- Native connection establishment duration.
- Bidirectional byte accounting.
- UDP datagram accounting.
- Suppressed audit events.

Metric attributes use bounded protocol, direction,
outcome, and rejection categories.

VM identities, runtime identifiers, destination addresses,
and target hostnames are not metric dimensions.

The local OpenTelemetry metric provider applies a
cardinality limit of 128.

The runtime owns periodic collection and configured
final collection through its local metric reader.

Local snapshots are emitted as metrics.snapshot events.
The snapshot data contract remains independent of the
logging backend.

Protocol-specific audit loggers independently limit
forwarding diagnostic events and account for suppression.

#### Tracing

Flow instrumentation supports explicitly supplied
OpenTelemetry tracer providers.

Cancellation and idle expiration are expected
flow lifecycle outcomes.

Connection and relay failures can be represented
as trace errors.

Production runtime tracing remains disabled.
Injected tracing providers support isolated qualification.

Network trace export and trace correlation in log records
are not enabled by this integration.

External telemetry export requires a separate design
decision covering configuration, privacy, resource limits,
and lifecycle ownership.

#### Telemetry and Logging Lifecycle

The following sequence represents successful controlled
shutdown of a host process with one authorized runtime.

```mermaid
sequenceDiagram
    participant H as Host
    participant L as Shared logger
    participant D as Dependency adapters
    participant R as VM runtime
    participant T as Local telemetry

    H->>L: Acquire logging resources
    H->>D: Install diagnostic adapters
    H->>R: Initialize runtime
    R->>T: Initialize runtime telemetry

    loop Runtime operation
        R->>L: Structured events
        R->>T: Record flow metrics
        T-->>L: Configured snapshots
    end

    H->>L: Emit shutdown request
    H->>R: Request controlled shutdown
    R->>R: Stop admission and network services
    R->>R: Drain handlers and workers
    R->>R: Destroy network stack
    R->>T: Final collection and shutdown
    T-->>L: Configured final metric snapshot
    R-->>H: Runtime cleanup completed

    H->>D: Stop diagnostic delivery
    H->>L: Emit final host event
    H->>L: Cleanup logging resources
    L-->>H: Cleanup result and diagnostics
    H->>H: Report failures independently
```

Normal runtime disconnection releases the runtime-owned
network and telemetry resources without closing the
process-owned logging sinks.

Controlled host shutdown normally publishes its request
event before runtime cancellation and listener closure.

A blocked shutdown request logging call must not prevent
network cancellation indefinitely. After a one-second grace
period, cancellation and listener closure are initiated
independently of the logging call.

A shutdown request logging timeout is a host failure,
even if subsequent resource cleanup succeeds.

A process-owned watchdog provides a 30-second fatal
termination budget after an operator shutdown signal.
It remains active through host operation, cleanup,
final failure reporting, and process termination.
Expiration results in exit code 1.

This fallback does not establish successful resource
cleanup, telemetry finalization, or log delivery.

A failed telemetry resource cleanup after successful
network shutdown is distinguished from incomplete
network cleanup. Both prevent runtime replacement.

A failed final metric collection is reported separately.
If all network and telemetry resources are successfully
released, the host may accept another authorized VM
connection.

Final collection and provider shutdown use independent
context-aware time budgets. This does not establish an
absolute completion deadline for all SDK operations.

A collection failure remains invalid observability
acceptance evidence, even when resource cleanup succeeds.

Incomplete network runtime shutdown remains fatal.
It does not establish that all logging producers have
stopped. The host therefore does not attempt normal
logging sink cleanup on this failure path.

After normal logging cleanup, historical delivery and
maintenance diagnostics remain available.

The host can emit an independent structured
logging.diagnostics report through stderr without
depending on a failed or already closed logging sink.

Diagnostic histories describe independent failure
domains. They must not be interpreted as exact
lost-record counts or current sink health indicators.

A final host.stopped event does not by itself establish
successful logging cleanup or successful process exit.

Logging cleanup does not establish unconditional shutdown
deadlines or power-loss durability.

Telemetry and logging failures do not modify network
policy authorization decisions.

#### Qualification Scope

The observability integration includes component tests,
race-enabled regression tests, Windows build validation,
privacy regression tests, and controlled dependency
diagnostic integration tests.

Native Windows and Hyper-V qualification remains separate
from local implementation validation.

Concurrent multi-VM scaling, external telemetry export,
and additional production operation requirements remain
outside the current integration scope.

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

### Native Acceptance Tooling

The native acceptance CLI architecture is defined in
[ADR-0011](adr/0011-native-acceptance-cli.md).

The local shutdown state machine in
`internal/acceptance/orchestrator` is an independently
qualified foundation of the native acceptance implementation.

```mermaid
flowchart TD
    A["Advance event"] --> B{"Terminal state?"}
    B -->|Yes| C["Reject without state change"]
    B -->|No| D{"Known active state?"}
    D -->|No| F["ShutdownFailed"]
    D -->|Yes| E{"Failure event?"}
    E -->|Yes| F
    E -->|No| G{"Expected event?"}
    G -->|No| F
    G -->|Yes| H["Apply successor state"]
```

Host and guest own separate local state machines.

The transition logic does not perform network operations,
process management, receipt parsing, or evidence validation.

Events represent externally validated operations.
Terminal states remain immutable and invalid transitions
fail closed.

Deterministic regressions cover successful sequences,
invalid transitions, failure events, terminal state
immutability, and uninitialized state rejection.

The state machine remains an independent component.
It does not itself establish successful acceptance execution.

#### Synchronization Receipts

The package `internal/acceptance/receipt` implements
the canonical HVC1 wire format defined in
[ADR-0011](adr/0011-native-acceptance-cli.md).

Parsing and serialization share structural validation.
Accepted input must match its canonical re-encoding.

Invalid input returns no partial receipt and exposes
no untrusted input in error messages.

The implemented codec and receipt correlation are stateless.
Run identifiers are generated from 128 bits of
cryptographically secure randomness.

#### Run Identity and Receipt Correlation

```mermaid
flowchart TD
    RNG["Cryptographic Random Source"] --> GEN["Run ID Generation"]
    GEN --> ID["128-bit Run ID"]
    ID --> AUTH["SHUTDOWN-AUTHORIZED"]
    AUTH --> READY["SHUTDOWN-READY"]
    READY --> STOP["HOST-STOPPED"]
    STOP --> ACCEPT["GUEST-ACCEPTED"]

    READY --> VALIDATE
    STOP --> VALIDATE
    ACCEPT --> VALIDATE

    subgraph VALIDATE["Receipt Correlation"]
        STRUCTURE["Structural Validation"]
        STRUCTURE --> KIND["Receipt Kind Validation"]
        KIND --> RUN["Run ID Correlation"]
        RUN --> HASH["SHA256 Correlation"]
        HASH --> COUNTERS["Monotonic Transfer Counters"]
    end

    VALIDATE --> RESULT{"Valid evidence?"}
    RESULT -->|Yes| PASS["Accept correlated evidence"]
    RESULT -->|No| FAIL["Reject inconsistent evidence"]
```

| Operation | Responsibility |
| --- | --- |
| `NewRunID` | Generate a nonzero random run identifier |
| `ValidateRun` | Validate structure, receipt kind, and run identity |
| `ValidateCompletion` | Correlate readiness, host shutdown, and guest completion |

Entropy failures and invalid identifiers are rejected.
Errors do not expose untrusted receipt contents.

Run identifiers correlate acceptance evidence but do not
authenticate its origin. Matching receipt hashes do not
replace independent host process exit and log verification.

Receipt ordering and replay rejection remain the
responsibility of the shutdown state machine and its
integration.

The native host handler now integrates bounded operator input,
typed evidence validation, artifact qualification, owned process
management, native regression execution, and shutdown coordination.

Standard and capacity modes share the same host orchestration.
Capacity mode additionally qualifies the retained capacity baseline
against both final evidence snapshots.

Canonical receipts remain separate from human-readable operator
instructions and regression output.

Regression and final acceptance TAP reports use exclusive atomic
publication without replacing pre-existing destinations.

The native guest handler integrates validated preflight,
managed service ownership, initial and recovered connectivity,
capacity qualification, transport recovery, and correlated shutdown.

The dormant guest preflight validates the persistent interface
without requiring a DHCP lease or a default route. After
service startup, acceptance waits for the expected IPv4
prefix, active default route, and gateway HTTP readiness.

Transport recovery independently observes source-address
availability before gateway HTTP probing. A missing default
route alone does not establish interruption.

Restoration requires the complete expected network
configuration and gateway reachability within the existing
recovery deadline.

The native DHCP client remains owned by the operating system.
Acceptance does not configure addresses or routes, run another
DHCP client, or substitute static addressing.

Both handlers use the shared acceptance contracts for typed profiles,
process management, operator communication, receipt correlation,
and exclusive evidence publication.

```mermaid
flowchart TD
    CLI["Native acceptance CLI"] --> HOST["Host handler"]
    CLI --> GUEST["Guest handler"]
    CLI --> VERIFY["Offline verify handler"]
    HOST --> ARTIFACT["Artifact and regression qualification"]
    HOST --> OBSERVE["Runtime and evidence observation"]
    GUEST --> SERVICE["Managed guest service"]
    GUEST --> PROBES["Network and capacity probes"]
    HOST --> SHUTDOWN["Correlated shutdown protocol"]
    GUEST --> SHUTDOWN
    SHUTDOWN --> HOSTREPORT["Host context, logs, exit and TAP"]
    SHUTDOWN --> GUESTREPORT["Guest network and TAP evidence"]
    PACKAGE["Qualified artifact package"] --> VERIFY
    HOSTREPORT --> VERIFY
    GUESTREPORT --> VERIFY
    VERIFY --> RESULT["Correlated offline result"]
```

Capacity recovery and shutdown explicitly coordinate held-flow
ownership with transport observations and resource release.
Operational failures remain distinct from observed transport loss.

All three native handlers and their CLI bindings are
implemented and development-qualified.

#### NixOS Managed Service Executable Trust

Native guest acceptance validates the fixed managed service
executable paths before acquiring service ownership.

The ordinary root-owned, non-writable directory contract
remains unchanged. The exact `/nix/store` root additionally
supports its root-owned sticky `1775` layout.

Store descendants, symbolic links, and executable files
retain their independent trust requirements.

This compatibility correction does not change production
connector policy, declarative guest networking, managed
service authorization, or resource ownership.

#### Rejected Transport Admission

The host acceptance lifecycle distinguishes rejected
transport admission from successful runtime acquisition.

An explicitly qualified rejection permits renewed listener
readiness during initial connectivity and transport recovery.
It does not advance the runtime identity or establish
successful connectivity.

The production host remains responsible for authorization.
Acceptance independently verifies the resulting lifecycle,
runtime identity, network evidence, and bounded recovery.

#### Declarative Acceptance Framework Refinement

[ADR-0012](adr/0012-declarative-acceptance-framework.md)
defines a reusable execution framework and declarative
scenario architecture for native acceptance.

The refinement separates scenario composition, generic
execution, reporting adapters, and qualified technical
components.

The generic framework is independent of host and guest
technology, acceptance profiles, and network operations.

Host, guest, and offline verification scenarios retain their
domain-specific contracts and resource ownership.

The framework implementation resides in
`internal/acceptance/framework`. It remains independent of
project-specific acceptance scenarios and technical components.

The declarative plan contract establishes ordered operations,
nested groups, and explicitly skipped steps with reasons.

Plan validation precedes execution and does not invoke
operations or finalization callbacks.

Step identities are unique across the complete plan.
Identities use lowercase ASCII letters, digits and hyphens,
begin with a letter, and are limited to 64 bytes.
Consecutive and trailing hyphens are not permitted.

Titles are limited to 256 bytes and explicit skip reasons
to 512 bytes. Invalid UTF-8, blank presentation text, and
control or format characters are rejected.

The maximum plan nesting depth is 16 step levels.
The total step count is limited to 1,024, including groups
and explicitly skipped steps.

Validation rejects invalid step definitions, empty groups,
duplicate identities, and cyclic compositions.

Validation state is local to each invocation.
Independent and concurrent validations do not mutate the
declared plan or share framework execution state.

The plan and result contracts are independently developed
framework components.

The result model defines stable lifecycle identities,
terminal state classification, and permitted transitions.

Step results support nested outcomes. Run results retain
execution, reporting, and finalization errors independently.

Combined errors preserve original error identities through
the standard Go error inspection contracts.

The internal sequential execution engine validates complete
plans before invoking operations.

It executes declared steps in order, composes nested group
outcomes, handles explicit skips, and classifies subsequent
steps as not run after failure or cancellation.

Context cancellation and deadline failures are retained.
Concurrent technical and context failures preserve their
original error identities.

The engine produces independent hierarchical result
snapshots without modifying the declared plan.

Leaf execution is delegated through a framework-internal
operation executor boundary. Technical acceptance checks
do not depend on this execution infrastructure.

The operation executor owns an independent progress
capability for each executed leaf operation.

Running and waiting transitions are validated and
serialized within the operation lifecycle.

A successful operation must resume before completing.
Failed or cancelled operations may terminate while waiting.

Invalid progress transitions remain recorded even when
their returned errors are ignored by technical operations.

Operation completion closes its progress capability.
Late observations cannot change completed execution state.

Wait observations do not establish or modify technical
execution deadlines.

The progress implementation introduces no background
workers or implicit asynchronous execution.

The sequential execution engine owns an injectable
time acquisition boundary.

The native clock preserves Go's monotonic time readings
where available.

Executed operations, groups, and the complete sequential
execution have independently measured durations.

Group and execution durations include their respective
traversal and aggregation overhead.

Skipped or unreached steps have zero elapsed duration.
Observed execution supplies timestamps for their terminal
events without measuring individual execution intervals.

Validation precedes time acquisition.

Negative clock differences are normalized to zero
without changing technical execution outcomes.

The timing abstraction does not establish deadlines,
create timers, introduce background workers, or modify
technical error classification.

Independent regression clocks allow deterministic time
advancement without real waiting periods.

The internal scenario execution boundary integrates
sequential execution with optional scenario finalization.

Plan validation, execution dependency validation, and
finalization budget validation precede execution.

A declared finalizer executes once after an initiated
scenario returns through its ordinary execution lifecycle.

This includes technical failure, cancellation, and
execution deadline failure.

The scenario retains ownership of its technical resources
and explicitly supplies its required finalization budget.

Cleanup receives a separately bounded context that
preserves execution context values without inheriting
execution cancellation or deadlines.

The framework introduces no implicit cleanup retries
or background workers.

Finalization failures remain independently identifiable
and cannot overwrite original execution failures.

A failed finalization prevents a successful overall
result, without altering recorded step outcomes.

Cleanup remains cooperative and does not guarantee
forced termination of noncooperative finalizers.

The internal sequential execution duration excludes
finalization.

The public `framework.Run` API integrates declarative plans,
typed framework configuration, sequential execution,
operation progress, timing, and scenario finalization.

The public API validates the complete execution request
before initiating execution or acquiring timestamps.

Its result measures the complete initiated execution and
finalization lifecycle.

Step and group durations retain their independent elapsed
intervals.

The public configuration declares the scenario finalization
budget, an optional reporter callback, and its reporting budget.

A declared finalizer requires a positive budget.
Negative finalization budgets are rejected.

A configured reporter requires a positive reporting budget.
Without a reporter, the reporting budget must be zero.

Invalid configuration is identified through
`framework.ErrInvalidConfig`.

A zero configuration is valid for scenarios without
finalization and without reporting.

The public run reuses the established internal execution
components without duplicating plan traversal or
finalization behavior.

Panic recovery is not part of the current run contract.

The framework defines a validated structured execution
event contract independent of reporting implementations.

Events carry execution and plan identities, execution-local
sequence identities, lifecycle states, timestamps,
subject-local elapsed durations, and applicable step
and parent identities.

The event model supports execution, step, wait, resume,
and finalization observations.

Terminal observations carry stable lifecycle outcomes
and bounded failure classifications where applicable.

The event model contains no raw technical error objects
or arbitrary diagnostic attribute maps.

Invalid event payloads are rejected using controlled
validation diagnostics that do not reproduce the payload.

Event text remains subject to bounded presentation
validation and scenario-owned information disclosure
responsibilities.

An independent execution event publisher establishes
execution correlation identities, event sequence numbers,
and observation timestamps.

Execution identities use 128 bits of cryptographic
randomness without an external identity dependency.

The publisher validates completed event values before
synchronous delivery to an explicitly supplied event sink.

Invalid events cannot consume sequence identities.

A validated delivery attempt consumes its sequence
identity even when the sink returns an error.

The publisher preserves sink errors and does not
automatically retry attempted deliveries.

The execution stream starts with a run-start event and
closes after a validated run-completion delivery attempt.

Sequence exhaustion and reentrant publication are rejected.

The publisher requires execution-local serialized calls.
Independent executions do not share publisher state.

No background workers, event queues, or persistent event
storage are introduced.

The publisher validates individual events and execution-level
stream boundaries. Complete step lifecycle ordering and plan
membership are established by the execution lifecycle observer.

The lifecycle observer integrates automatic run, step, group,
progress, and finalization events into the existing execution
engine.

Observed and unobserved executions share the same execution
and finalization implementation.

Each declared step receives one terminal publication attempt
during ordinary observed execution completion.

Skipped and unreached steps produce terminal events without
artificial start events. Unreached hierarchies retain declared
parent relationships and preorder.

Progress transitions and their synchronous event deliveries
are serialized within each operation.

A condition variable coordinates logical delivery ownership
without holding framework mutexes during external reporter
callback invocation.

Operation completion drains active progress delivery,
closes the observation capability, and releases its observer
reference.

Reporter callbacks must not reenter active progress mutation
methods of the same operation.

Returned event sink errors do not interrupt ordinary
technical execution or finalization.

The first reporting error remains independently available
in the canonical run result and prevents overall success.

A terminal publication failure changes the canonical
result without repeating the terminal event.

Observed execution measures synchronous reporting overhead
within enclosing lifecycle intervals. Individual elapsed
durations exclude delivery of their respective terminal events.

The public reporter contract accepts a context and a
structured execution event.

Typed framework configuration enables synchronous reporting
without changing scenario composition or technical operations.

Each event delivery receives an independently bounded
cooperative reporting context.

Active step observations inherit execution cancellation and
deadlines. Run boundaries, terminal step observations, and
finalization observations preserve context values without
inheriting execution cancellation or deadlines.

Reporting deadlines do not modify technical operation
deadlines or the independent cleanup budget.

Returned reporter errors and reporting context failures
remain independently identifiable as mandatory reporting
failures.

A nil reporter retains unobserved execution behavior.

Configured reporter resources remain owned by their caller.
The framework does not implicitly close shared resources.

Independent executions retain independent publication
state. Owners of shared stateful reporters must provide
appropriate synchronization.

The framework does not introduce asynchronous delivery
workers to simulate cancellation of noncooperative reporters.

The self-contained console reporter resides in
`internal/acceptance/framework/console`.

It implements the public reporter contract independently
of technical acceptance operations and the execution core.

Its declarative configuration requires an explicitly
supplied caller-owned diagnostic output writer.

The reporter translates validated lifecycle events into
durable plain text lines containing hierarchical step
presentation, elapsed durations, declared wait information,
terminal outcomes, and bounded failure classifications.

The console presentation state validates execution identities,
event ordering, applicable step transitions, and completion
boundaries independently of technical acceptance.

Presentation state is limited to 1,024 steps and 16 step
hierarchy levels, matching the declarative plan contract.

The reporter does not retain an unbounded event history or
establish technical acceptance independently of the framework.

Accepted event identities remain consumed after output or
reporting context failures, allowing subsequent lifecycle
completion reporting without implicit publication retries.

Invalid observations do not modify presentation state.

Writer ownership remains with the caller. The console
reporter introduces no implicit writer closure, terminal
configuration changes, input consumption, or background
workers.

Plain text rendering introduces no terminal redraw control
sequences and does not modify canonical receipt protocols.

The standalone console reporter documentation resides in
`internal/acceptance/framework/console/README.md`.

It defines the configuration, integration, and ownership
contracts.

Interactive console rendering, optional observability, and
scenario migration remain subsequent implementation
milestones.

The self-contained framework documentation resides in
`internal/acceptance/framework/README.md`.

Prefer framework-independent acceptance operations using
ordinary context-aware Go functions.

The qualified `framework.Check` adapter integrates these
functions into the generic operation contract without
requiring framework dependencies in their implementation.

Adaptation does not execute the check. Invocation preserves
the supplied context and original error and introduces no
implicit deadline, retry, progress observation, or worker.

The execution engine retains responsibility for generic
lifecycle instrumentation and acceptance outcome handling.

Progress-aware operations may use the narrow framework
progress interface when additional observations are required.

Framework configuration will remain declarative and
independent of project-specific acceptance profile formats.

Optional framework observability adapters may integrate
go-logx structured logging and OpenTelemetry metrics
and traces.

The generic execution model remains independent of these
implementations. Telemetry provider ownership, configuration,
and external data transmission remain explicit.

Optional diagnostics do not replace mandatory acceptance
evidence or result validation.

#### Offline Verification and Package Integration

The host publishes a versioned qualification context containing
the actual shutdown baseline, accepted receipts, logging
sink identity and digest information, and the retained
capacity baseline where applicable.

The offline verify handler independently checks the artifact
package, final structured host evidence, successful process
exit, exact TAP contracts, and guest network and shutdown
evidence. The accepted host and guest completion receipts
must match exactly.

Capacity mode additionally replays the capacity evidence
contract against the same independently acquired host
logging snapshots.

Offline verification does not perform live acceptance
operations and does not modify supplied evidence.

The native acceptance archive includes Windows/amd64 and
Linux/amd64 CLI executables and public YAML profiles.
The existing reference tooling remains available.

The standard offline integration path has passed through
the actual packaged executable with real Windows artifacts
and synthetic qualified runtime evidence.

A complete positive capacity replay, complete behavioral
equivalence, and actual Windows and Hyper-V acceptance
remain outstanding.

See [ADR-0011](adr/0011-native-acceptance-cli.md) for the complete
implementation and qualification boundaries.

### Compatibility and Regression

The project maintains four complementary validation levels:

- Unit tests.
- Component integration tests.
- Windows host integration tests.
- Real Hyper-V end-to-end acceptance tests.

Reusable acceptance scripts produce machine-readable
test reports.

The validated operating systems and dependency versions
are recorded in the
[compatibility baseline](https://github.com/DaniDeer/hyperv-connect/blob/main/tests/acceptance/COMPATIBILITY.md).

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

The project transition subsequently updated the canonical
Go compiler to version 1.26.12.

All canonical local quality gates and the complete local
Nix integration checks passed following this update.

Downstream platform integration remains pending. Real Hyper-V
runtime acceptance for the transitioned package and host is
recorded in the final observability requalification; it does
not cover every operating environment or the open limitations
below.

Flake evaluation additionally covers aarch64-linux.
Native Linux ARM64 verification is covered by hosted CI.
Native Hyper-V acceptance with an ARM64 guest remains
unvalidated.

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

External UDP forwarding to explicitly authorized native
DNS destinations has been demonstrated during research
acceptance.

Direct enterprise DNS access remains distinct from
gateway-local native host address resolution.

Consuming platform DNS configuration, resolver behavior,
fallback selection, and complete naming integration
remain subject to further implementation and acceptance.

### Known Limitations

- External UDP forwarding is currently limited to IPv4 unicast.
- Native acceptance of the transitioned implementation passed
  for the recorded scope; subsequent runs must still qualify
  relevant code and dependency changes.
- QUIC and HTTP/3 compatibility remain unvalidated.
- IPv6 packet forwarding is not implemented.
- Broader DNS protocol support remains open.
- Concurrent multi-VM operation is not implemented.
- Pending TCP endpoint creation cannot be canceled directly
  through the current gVisor forwarder API.
- TCP callback accounting depends on the pinned gVisor
  forwarder contract and requires requalification after
  dependency updates.
- Integrated cancellation during blocked gVisor writes
  remains unvalidated.
- Unexpected internal service termination propagates to
  the runtime. Complete propagation of individual service
  cleanup operation errors remains open.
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
is the selected implementation baseline for the initial
hyperv-connect project.

Native research acceptance has demonstrated transparent
IPv4 networking, authorized external TCP and UDP forwarding,
protocol-specific policy enforcement, automatic guest
network configuration, transport recovery, UDP flow
expiration, tuple recovery, and controlled runtime shutdown.

Existing gVisor components and native operating system
networking provide the foundation for these capabilities.

Declarative guest networking has been validated through
native operating system network management and signed
incremental offline deployment.

Managed guest forwarder process supervision is implemented
and validated through automated configuration evaluation
and isolated readiness tests.

The transitioned implementation passed its local six-gate
quality verification, local Nix integration qualification,
and native Windows and Hyper-V acceptance for the scope
recorded in [Technology Evaluation](evaluation.md). Merged-main
workflow `50671966306` passed all hosted validation jobs and
the GitHub Pages deployment.

Concurrent multi-VM operation, sustained performance,
broader protocol compatibility, complete operational
integration, and production deployment remain subject
to subsequent implementation and qualification.

The current implementation does not establish
production readiness.

Significant architecture decisions are recorded in
[ADRs](adr/README.md).

Historical evaluation evidence is preserved in
[Technology Evaluation](evaluation.md).

Development priorities are maintained in the
[Roadmap](roadmap.md).
