# ADR-0009: Runtime Lifecycle Accounting

## Status

Accepted on 2026-12-21.

Implementation qualification, hosted review, and native
acceptance remain separate requirements.

## Context

The post-observability architecture provides independent
runtime ownership, bounded shutdown coordination, and
runtime-local telemetry.

The deep repository review identified two remaining gaps
in [issue #10](https://github.com/DaniDeer/hyperv-connect/issues/10):

- Unexpected internal gateway service termination was
  logged without cancelling the affected runtime.
- Asynchronous gVisor TCP callbacks could be scheduled
  before runtime admission but start after shutdown began.

The upstream TCP forwarder does not provide an explicit
callback admission or drain interface.

Its endpoint creation API does not accept a cancellation
context.

## Considered Alternatives

- Retain callback admission only after callback startup.
- Rely on upstream network stack destruction for callback
  accounting.
- Maintain a modified gVisor dependency.
- Introduce bounded runtime-owned dispatch accounting
  around the existing upstream interfaces.

Admission after callback startup cannot establish complete
accounting for already scheduled callbacks.

Upstream stack destruction does not guarantee coverage
of endpoints created concurrently with its wait operation.

A dependency fork would introduce additional maintenance
and qualification responsibilities.

## Decision

Preserve the existing gVisor dependency and introduce
runtime-owned lifecycle accounting.

### Service Failure Propagation

Use cause-aware runtime cancellation.

An unexpected HTTP, UDP, DNS, or DHCP service worker
termination cancels the affected runtime with a bounded
service failure classification.

This applies to unexpected successful returns as well
as returned service errors.

Individual request or response failures do not constitute
fatal service termination.

The first established cancellation cause is preserved.

The host may accept another authorized VM connection
only after successful cleanup of the affected runtime.

### TCP Callback Admission

Register runtime ownership before invoking the upstream
asynchronous TCP forwarder.

Maintain bounded pending request accounting using the
upstream transport endpoint identity.

Distinguish pending request completion from complete
callback resource release.

A pending request occupies its in-flight slot until
upstream request completion.

Runtime ownership continues until the callback has
completed all associated processing and resource cleanup.

Preserve the upstream in-flight limit and the independent
TCP session admission limit.

The accounting contract is qualified against the pinned
gVisor revision:

`v0.0.0-20260924194411-c5fddb1390aa`

Duplicate requests and requests rejected by the upstream
in-flight limit must not create additional callback ownership.

The dispatch and request completion boundaries are
serialized. Endpoint creation and relay processing do not
execute while holding this serialization lock.

Request completion may perform network operations while
holding the lock. A blocked completion can therefore
delay other forwarder dispatch operations.

Dependency upgrades require renewed qualification of
the upstream callback contract.

### UDP Dispatch Ownership

Account for the complete synchronous upstream UDP
dispatch operation.

Preserve independent ownership of asynchronous UDP
relay workers.

Do not dispatch additional unmatched UDP traffic after
runtime admission has stopped.

Runtime telemetry remains available until admitted dispatch
operations and flow workers have released their ownership.

### Shutdown Failure Handling

Preserve the existing ordered shutdown operations and
shared network cleanup budget.

Pending and active callbacks participate in runtime drain.

A callback that does not finish within the shutdown
budget prevents successful network cleanup.

Incomplete network cleanup remains a fatal condition.
It must not result in runtime replacement or normal
release of shared logging resources.

The existing process-owned shutdown watchdog remains
applicable to controlled host interruption.

## Consequences

The implementation establishes accounting for callbacks
before asynchronous execution and propagates unexpected
internal service termination to the runtime lifecycle.

No new dependency, dependency fork, network listener,
or external telemetry exporter is introduced.

Protocol-specific policy evaluation and existing flow
capacity limits remain unchanged.

Direct cancellation of blocked upstream endpoint creation
remains unavailable.

Fatal failure handling is not a guarantee of graceful
resource release under every blocking condition.

Complete propagation of individual service cleanup errors
and native failure-injection qualification remain separate
requirements.

The accounting contract requires renewed regression
qualification when the upstream forwarder changes.
