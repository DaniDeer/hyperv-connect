# ADR-0010: Runtime Resource Capacity

## Status

Accepted on 2026-12-21.

Local implementation qualification, hosted integration,
and native acceptance remain separate requirements.

## Context

The deep repository review identified fixed external
forwarding limits and incomplete internal service
admission boundaries.

The finding is tracked by
[issue #13](https://github.com/DaniDeer/hyperv-connect/issues/13).

The resource architecture must support predictable
single-runtime admission and cleanup while preserving
independent ownership for future multi-VM operation.

## Considered Alternatives

- Preserve fixed forwarding limits.
- Introduce unrestricted operator-defined limits.
- Introduce process-wide shared admission managers.
- Introduce validated, bounded, per-runtime resource settings.

Fixed limits do not support deployment-specific sizing.

Unrestricted limits could invalidate the intended
resource ownership and shutdown assumptions.

Process-wide admission would introduce unnecessary
interdependence between runtime generations and future
concurrent VM connections.

## Decision

Use validated, declarative, per-runtime resource settings.

Compile the settings before runtime resource acquisition.

Preserve default behavior for existing configurations
that omit the resources section.

### Configuration Contract

| Configuration property | Default | Permitted range |
| --- | ---: | ---: |
| `tcp.maxActiveSessions` | 8 | 1-128 |
| `tcp.maxInFlight` | 32 | 1-256 |
| `udp.maxActiveFlows` | 32 | 1-512 |
| `http.maxConnections` | 16 | 1-128 |
| `dns.maxTCPConnections` | 16 | 1-128 |
| `dns.maxUDPRequests` | 32 | 1-256 |
| `dns.maxConcurrentLookups` | 32 | 1-128 |

All limits are expressed as positive integers.

Explicit zero, negative values, non-integer values,
and values exceeding the supported maximum are invalid.

The permitted configuration ranges are architectural
guardrails, not performance or deployment guarantees.

Example host configuration fragment:

```yaml
resources:
  tcp:
    maxActiveSessions: 8
    maxInFlight: 32
  udp:
    maxActiveFlows: 32
  http:
    maxConnections: 16
  dns:
    maxTCPConnections: 16
    maxUDPRequests: 32
    maxConcurrentLookups: 32
```

The resource configuration does not modify destination
authorization or enable external forwarding.

### Upgrade and Rollback Compatibility

The optional resources section extends configuration
schema version 1.

Existing version-1 configurations without this section
remain accepted.

Older host implementations reject unknown configuration
fields, including the resources section.

Preserve strict unknown-field rejection.

Deploy the updated host binary before introducing
the resources section.

Treat host binaries and their matching configurations
as a coordinated upgrade and rollback unit.

Before deployment, retain the previous host binary
and its validated configuration as a compatibility
reference.

During rollback, stop the updated host and preserve
the current authorized configuration.

Prepare a separate rollback configuration from the
current settings by removing the unsupported resources
section.

Preserve current VM assignments, destination authorization,
DNS policy, and telemetry settings, including changes
approved after the original deployment.

Compare the rollback configuration with the retained
reference to identify compatibility differences without
reverting subsequent authorized policy changes.

Validate the rollback configuration using the configuration
loader from the exact previous host source revision in an
isolated non-production environment.

Do not launch the previous host executable solely to
validate configuration. A regular host launch opens
the Hyper-V service listener.

Use a configuration-only test that calls the previous
host configuration loader without starting networking,
logging sinks, or the host runtime.

Do not restore an outdated configuration wholesale.

Abort rollback if current security or operational
requirements cannot be preserved.

The previous binary does not implement the new configurable
resource limits or internal service admission contracts.
Accept this operational limitation explicitly before rollback.

Do not remove unrelated configuration fields or weaken
network policy to achieve compatibility.

### External TCP and UDP Admission

Maintain independent TCP session and UDP flow managers.

The TCP session limit bounds admitted session ownership,
including endpoint establishment.

The TCP in-flight limit applies to pending upstream
forwarder requests and corresponding runtime callback
accounting.

Pending request completion releases in-flight capacity.

Complete callback termination releases runtime ownership.

Capacity exhaustion must not create unauthorized native
transport connections.

Existing admitted flows remain operational while additional
requests are rejected at capacity.

Released session and flow capacity permits subsequent
admission.

### Internal TCP Services

Apply independent connection limits to internal HTTP
and DNS-over-TCP services.

Acquire application-level connection capacity before
accepting another connection from the underlying listener.

Release capacity when the admitted connection closes.

Listener shutdown must release blocked admission operations.

Underlying network stack handshake and backlog behavior
remain separate from the application connection limits.

A saturated service therefore does not promise immediate
TCP connection refusal.

### DNS Processing

Use one shared external address lookup budget for
DNS-over-TCP and DNS-over-UDP.

Reject excess external lookup requests with SERVFAIL.

Local gateway records do not consume external lookup
capacity.

Bound UDP request processing before creating asynchronous
request workers.

Drop excess UDP datagrams without creating an additional
application-level request queue.

Maintain bounded DNS response sizing and runtime
context cancellation.

Record UDP capacity drops through aggregated service
diagnostics rather than unrestricted per-packet logging.

### DHCP Processing

Replace the unbounded asynchronous upstream DHCP request
dispatch with a synchronous runtime-owned service.

Process supported DHCP messages sequentially.

Preserve managed guest address configuration, subnet
information, gateway, DNS, MTU, and lease options.

Validate request boundaries and supported message types
before allocating address-pool resources.

Preserve a finite runtime-local address pool.

Do not claim complete DHCP server functionality or
time-based lease reclamation.

### Lifecycle and Shutdown

Associate service admission, request workers, forwarding
handlers, and resource state with the network runtime.

Cancel internal DNS lookups during runtime shutdown.

Close service listeners and sockets and drain admitted
runtime handlers and service workers.

Destroy the network stack before releasing runtime-local
telemetry resources.

Preserve independent host transport and logger ownership.

Do not reuse a runtime after unsuccessful shutdown.

The lifecycle accounting contract remains governed by
[ADR-0009](0009-runtime-lifecycle-accounting.md).

## Consequences

Existing configurations remain compatible with the
default resource settings.

Operators can configure the supported admission limits
without modifying the forwarding implementation.

Independent resource limits reduce interference between
protocols and internal services.

Saturation and recovery behavior remains explicit and
locally testable.

Managed DNS and DHCP service behavior introduces additional
maintenance and protocol compatibility responsibilities.

The configured limits do not establish an absolute bound
on total process memory, goroutines, network buffers,
upstream stack state, or operating system resources.

Long-duration resource stability, capacity at maximum
configuration values, deployment-specific performance,
and concurrent multi-VM behavior require separate
qualification.

Native Windows and Hyper-V requalification is required
before accepting the changed implementation as a new
native baseline.
