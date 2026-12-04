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
| Windows host | Host-side connectivity and integration |
| Linux guest | Native application networking |
| Connector | Host-guest integration where required |
| Access policy | Authorization and permitted connectivity |
| External network | Existing network and proxy infrastructure |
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

The current technology evaluation investigates selective
integration of existing networking components.

The isolated experimental configuration consists of:

- Native Linux applications and networking.
- A native Linux TAP interface.
- A persistent guest TAP configuration.
- The existing gvforwarder implementation.
- An optional TAP persistence patch for gvforwarder.
- Reproducible gvforwarder packaging with Nix.
- Native Hyper-V socket transport.
- Host-side virtual machine identity validation.
- Independent gVisor network runtimes.
- Internal HTTP, UDP, and DNS services.
- Destination-based TCP policy enforcement.
- Bounded TCP session management.
- Bidirectional TCP streaming relay.
- Runtime context cancellation and controlled cleanup.
- Automatic transport reconnection.
- Controlled Windows host process shutdown.

### Experimental Data Path

```mermaid
flowchart TD
    subgraph Guest["Linux guest"]
        A["Native Linux applications"]
        B["Persistent TAP interface"]
        C["gvforwarder"]

        A <--> B
        B <--> C
    end

    D["Hyper-V socket transport"]

    subgraph Host["Windows host"]
        E["VM authorization"]
        F["Independent network runtime"]
        G["gVisor network stack"]
        H["Destination policy"]
        I["TCP session manager"]
        J["Bidirectional streaming relay"]
        K["Internal network services"]
        L["Isolated loopback test target"]

        E <--> F
        F <--> G
        G <--> H
        G <--> K
        H <--> I
        I <--> J
        J <--> L
    end

    C <--> D
    D <--> E
```

The experimental data path forwards approved test traffic
only to isolated local test destinations.

External network forwarding remains disabled.

### Guest Integration

The guest uses a native Linux TAP interface to expose
standard networking capabilities to Linux applications.

The existing gvforwarder implementation transports
Ethernet frames through Hyper-V sockets.

The optional TAP persistence extension allows the guest
interface configuration to survive transport interruption.

The extension has been submitted upstream.

Nix packaging provides a reproducible build of the
experimentally validated guest connector.

The guest networking interface and connector integration
should remain independent of individual applications.

Declarative installation, network configuration, and
service management require further evaluation.

### Host Integration

The Windows host experiment uses a Go implementation
to coordinate existing networking components.

Host-side responsibilities include:

- Hyper-V socket connection acceptance.
- Virtual machine identity validation.
- Network runtime initialization.
- Destination policy enforcement.
- TCP session admission and resource limits.
- Bidirectional streaming relay.
- Internal service management.
- Runtime cancellation and cleanup.
- Controlled host process termination.

The experiment does not introduce a custom kernel driver
or a custom TCP/IP stack.

### Runtime Isolation

Each authorized VM transport connection receives an
independent network runtime.

The runtime owns:

- Its transport context.
- Its virtual network switch.
- Its gVisor network stack.
- Its internal network services.
- Its TCP session manager.
- Its admitted TCP handlers.

The Hyper-V listener and VM authorization remain associated
with the Windows host process.

The current experiment processes one authorized VM
transport connection at a time.

Independent runtime creation and cleanup have been
validated across consecutive VM transport connections.

Concurrent multi-VM isolation has not yet been validated.

### Context Hierarchy

```mermaid
flowchart TD
    A["Host process context"]
    B["VM runtime context"]
    C["TCP session context 1"]
    D["TCP session context 2"]
    E["Additional session contexts"]

    A --> B
    B --> C
    B --> D
    B --> E
```

TCP session contexts derive from the VM runtime context.

The VM runtime context derives from the host process
context.

Transport disconnection cancels the affected runtime.

Controlled host process interruption cancels the host
process context and its derived runtime and session contexts.

### Runtime Shutdown

The runtime shutdown procedure executes the following
ordered cleanup steps:

1. Stop new handler admission.
2. Cancel the runtime context.
3. Close the transport connection.
4. Shut down internal network services.
5. Drain admitted TCP handlers.
6. Drain registered service workers.
7. Destroy the network stack.

The shutdown coordinator applies a shared time budget
to the ordered cleanup operations.

Incomplete runtime cleanup is treated as fatal rather
than allowing a subsequent runtime to start.

Successful cleanup and recovery have been validated for
established concurrent TCP sessions.

The current implementation does not guarantee bounded
cleanup under every possible failure condition.

### Protocol Support

The experimental architecture has demonstrated:

| Capability | Experimental status |
| --- | --- |
| IPv4 networking | Validated within the isolated network |
| ARP | Validated within the isolated network |
| TCP | Validated within the isolated network |
| UDP | Internal service communication validated |
| ICMP | Internal communication validated |
| DNS over UDP | Internal resolution validated |
| DNS over TCP | Internal resolution validated |
| TCP streaming relay | Validated with isolated local targets |
| Concurrent TCP sessions | Eight concurrent sessions validated |
| External TCP connectivity | Not validated |
| External UDP connectivity | Not validated |
| QUIC and HTTP/3 | Not validated |
| IPv6 | Not evaluated |
| Path MTU Discovery | Not comprehensively evaluated |

TCP and UDP require different transport handling and
resource management.

Successful TCP relay validation does not establish
external UDP or QUIC compatibility.

The complete target protocol scope is maintained in
[Requirements](requirements.md).

### Security Boundaries

The experimental architecture includes:

- Explicit VM identity validation.
- Rejection of unauthorized VM connections.
- Destination-based TCP access policy.
- Explicit local test forwarding modes.
- Bounded concurrent TCP sessions.
- Runtime-specific connection state.
- Controlled cleanup before runtime replacement.
- External forwarding disabled by default.

The experiment must not be interpreted as authorization
to forward traffic to external networks.

External connectivity must be evaluated separately
in an authorized environment and must respect existing
host and organizational security policies.

Host-side connectivity must not circumvent existing
firewall, VPN, proxy, or network segmentation controls.

### Known Limitations

The current experimental architecture retains several
unresolved limitations:

- External connectivity has not been validated.
- External UDP forwarding has not been implemented.
- External DNS integration remains open.
- QUIC and HTTP/3 compatibility remain unvalidated.
- Concurrent multi-VM isolation remains unvalidated.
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
- Declarative guest network restoration after operating
  system restarts remains unvalidated.
- Recovery after network and VPN changes remains unvalidated.
- Docker and representative developer workload compatibility
  remain unvalidated.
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

The networking architecture has not yet been selected.

The Hyper-V socket-based userspace networking experiment
has demonstrated promising isolated networking,
streaming, reconnection, and lifecycle behavior.

However, the remaining connectivity, security, operational,
and compatibility requirements must be evaluated before
selecting the production architecture.

The current experimental configuration is an evaluation
candidate, not the selected production architecture.

Significant architecture decisions are recorded in
[ADRs](adr/README.md).

Evaluation and implementation progress are tracked in
the [Roadmap](roadmap.md).
