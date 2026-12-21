# ADR-0008: Shared Host Logging Lifecycle

## Status

Accepted on 2026-12-17.

Implementation and integrated qualification remain separate
requirements.

## Context

The qualified networking implementation uses a combination
of standard Go diagnostic logging, structured slog logging,
rate-limited audit events, and OpenTelemetry instrumentation.

At the time of this decision, each gateway runtime
created its own structured logging handler.

The host requires shared logging resources, declarative
configuration, consistent structured events, optional file
logging, and explicit cleanup ownership.

## Considered Alternatives

- Continue using independent standard library logging handlers.
- Adopt Logrus as the application logging API.
- Reuse the released go-logx library with the standard slog API.

## Decision

Use go-logx v0.1.0 as the host logging factory.

The Windows host composition root owns one logger factory
result for the process lifetime.

Runtime loggers borrow the shared logging resources and
attach runtime-specific context. They do not acquire or
release logging sinks independently.

Application components consume the standard slog.Logger
API through explicitly supplied dependencies.

Do not introduce a direct go-filesink dependency.
File management is delegated to go-logx and its backend.

### Configuration

Logging configuration belongs to the telemetry.logging
section of the declarative host configuration.

The default console output is JSON on standard error at
INFO level.

File logging is disabled unless a file configuration with
a valid path is supplied.

Console and file logging have independently configured levels.

Supported levels are debug, info, warn, and error.

At least one logging output must remain enabled.

Local metric snapshot output requires at least one logging
sink that accepts INFO-level events.

Logging level selection also filters ordinary INFO-level
audit and lifecycle events. It does not change policy
admission, enforcement, or metric instrumentation.

Existing configurations without logging settings remain
valid.

Configured file acquisition failures prevent host startup.

The qualified default go-logx file policy is used without
local overrides.

### Structured Events

Replace remaining first-party Research logging messages
with stable structured event names and typed attributes.

Preserve established flow and metric event contracts.

Attach process and runtime identity at their respective
ownership boundaries.

Use process-scoped opaque virtual machine references
rather than logging raw Hyper-V virtual machine identifiers
by default.

Do not include application payloads, sensitive destination
details, or unfiltered third-party diagnostic messages.

Third-party logging adaptation belongs to the host
composition boundary.

External diagnostic APIs are isolated in
internal/dependencylog.

Logrus, gVisor, and OpenTelemetry process diagnostics use
controlled adapters installed by the host composition root.

HTTP servers receive explicit per-server error loggers.

Dependency diagnostics preserve bounded severity and
source categories while excluding arbitrary messages,
untrusted fields, and raw error details.

Rate-limited suppression is accounted for independently
of network audit event suppression.

CLI bootstrap diagnostics use bounded failure categories
without serializing raw parser errors or argument values.

### Lifecycle

Stop network producers and finalize runtime telemetry before
releasing the host-owned logger resources.

Emit the final host lifecycle event before logger cleanup.

Handle logger cleanup errors explicitly.

For controlled operator shutdown, the host normally emits
the shutdown request event before cancelling the runtime
and closing the listener.

The shutdown request logging call has a one-second grace
period. If it does not return within that period, runtime
cancellation and listener closure are initiated independently
of logging.

Exceeding this grace period constitutes a host failure.
It must not be interpreted as successful shutdown evidence.

A process-owned watchdog remains active after an operator
shutdown signal, including host operation, cleanup,
final failure reporting, and process termination.
Expiration of the 30-second shutdown budget requests
fatal process termination with exit code 1.

Fatal termination does not guarantee completion of deferred
cleanup, final telemetry collection, or log delivery.
The watchdog is not a substitute for graceful shutdown.

Incomplete network runtime shutdown is fatal and does
not establish that logging producers have stopped.
Normal logger cleanup is not attempted on this path.

Runtime drain includes pending TCP callbacks and admitted
UDP dispatch operations as defined by
[ADR-0009](0009-runtime-lifecycle-accounting.md).

Final runtime telemetry collection and provider release
must not proceed following incomplete network drain.

Telemetry cleanup failure after successful network
shutdown is classified separately and remains fatal.

Final metric collection failure is a distinct diagnostic
failure, not evidence of incomplete resource cleanup.
It is reported through a structured error event.

The host may accept another authorized VM connection
after a collection failure only if network cleanup,
callback deregistration, and provider shutdown succeed.

Final collection and provider shutdown receive independent
context-aware time budgets.

A failed collection invalidates successful observability
acceptance, even when runtime resource cleanup succeeds.

After normal network shutdown, external process
diagnostic delivery stops before logger cleanup.

Final historical logging diagnostics can be reported
through an independent stderr output. This report does
not depend on the managed logging resources.

Delivery diagnostics are historical evidence rather than
exact lost-record counts or current sink health indicators.

Logger cleanup does not establish a guaranteed completion
deadline or power-loss durability.

### Telemetry Boundaries

Preserve existing OpenTelemetry providers, instrumentation,
metric cardinality limits, and runtime resource ownership.

Do not introduce implicit exporters, telemetry listeners,
or new network policy behavior.

Trace and span correlation in log records remains a
separate development decision.

Production tracing and network telemetry export remain
disabled.

The implementation does not introduce additional network
exporters, listeners, or implicit external communication.

## Consequences

The application obtains qualified file rotation, retention,
buffering, compression, delivery diagnostics, and logging
resource management without implementing another file backend.

Existing acceptance procedures must be updated to validate
structured JSON lifecycle evidence.

The observability integration requires component, race,
Windows, and native Hyper-V qualification.

Concurrent multi-VM implementation remains outside the
current milestone.
