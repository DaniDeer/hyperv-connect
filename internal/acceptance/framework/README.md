# Declarative Acceptance Framework

A reusable Go framework for declaring, executing,
observing, and qualifying acceptance procedures.

The framework separates technical acceptance operations
from generic execution, result handling, lifecycle
management, reporting, and observability.

The current implementation establishes the declarative
plan and result contracts, transparent operation adaptation,
the internal sequential execution engine,
execution-scoped operation progress, injectable
execution timing, controlled scenario finalization,
public run orchestration, the structured execution
event contract, execution-scoped event publication,
automatic lifecycle event integration, and public
reporter configuration.

The framework provides synchronous observed and unobserved
execution through its public API.
The self-contained console adapter provides durable
plain text reporting through the public reporter contract.

Interactive console rendering, logging, and telemetry
adapters remain subsequent development milestones.

## Design Principles

- Self-contained framework implementation and tests.
- Typed declarative acceptance plans.
- Minimal integration effort for acceptance operations.
- Explicit dependencies and resource ownership.
- Deterministic execution and bounded resource use.
- Presentation-independent acceptance results.
- Batteries-included reporting and observability.
- No implicit parallelism, registration, or discovery.
- Independent behavioral and boundary qualification.

The framework core uses the Go standard library.

Project-specific acceptance profiles, technical components,
evidence protocols, and platform integration remain
outside the generic framework.

## Architecture

| Component | Responsibility | Status |
| --- | --- | --- |
| `plan.go` | Declarative plan and step contracts | Implemented |
| `result.go` | Lifecycle states and result model | Implemented |
| `operation.go` | Framework-independent checks | Implemented |
| `execution.go` | Sequential execution and outcome aggregation | Implemented |
| `progress.go` | Execution-scoped operation lifecycle and progress | Implemented |
| `timing.go` | Monotonic elapsed time and injectable clock | Implemented |
| `finalization.go` | Scenario-owned cleanup integration | Implemented |
| `run.go` | Public run orchestration and typed configuration | Implemented |
| `event.go` | Structured execution event model and validation | Implemented |
| `event_publisher.go` | Execution identity and event publication | Implemented |
| `lifecycle.go` | Automatic execution observations | Implemented |
| `reporter.go` | Public reporter contract and bounded delivery | Implemented |
| Extended configuration | Concrete adapter and telemetry settings | Planned |
| [`console/`](console/README.md) | Durable plain text reporting | Implemented |
| Interactive console rendering | Terminal progress and animation | Planned |
| Logging adapter | Structured go-logx integration | Planned |
| Telemetry adapter | OpenTelemetry metrics and traces | Planned |

The architecture follows
[ADR-0012](../../../docs/adr/0012-declarative-acceptance-framework.md).

## Quick Start

The framework integrates ordinary context-aware Go
functions through declarative acceptance plans.

Use the public `Run` function to execute a complete
scenario synchronously.

The following example can run from a command package
inside the hyperv-connect repository. It verifies the
repository's `go.mod` file when executed from the
repository root.

~~~go
package main

import (
    "context"
    "errors"
    "fmt"
    "os"

    "github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func verifyModuleFile(ctx context.Context) error {
    if err := ctx.Err(); err != nil {
        return err
    }

    info, err := os.Stat("go.mod")
    if err != nil {
        return err
    }

    if !info.Mode().IsRegular() || info.Size() == 0 {
        return errors.New("invalid module file")
    }

    return nil
}

func main() {
    plan := framework.Plan{
        ID:    "module-verification",
        Title: "Verify project module",
        Steps: []framework.Step{
            {
                ID:        "module-file",
                Title:     "Verify module file",
                Operation: framework.Check(verifyModuleFile),
            },
        },
    }

    result := framework.Run(
        context.Background(),
        plan,
        framework.Config{},
    )

    if err := result.Err(); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }

    fmt.Printf(
        "%s: %s (%s)\\n",
        result.PlanID,
        result.State,
        result.Elapsed,
    )
}
~~~

The technical check has no framework-specific dependencies.

Plan composition supplies the integration boundary.
The framework owns execution lifecycle, progress capability,
hierarchical timing, finalization, and result aggregation.

The example demonstrates unobserved execution and prints
its own result.

For automatic lifecycle presentation, configure the
[console reporter](console/README.md) through the public
reporter contract.

## Public Run API

~~~go
func Run(
    ctx context.Context,
    plan Plan,
    config Config,
) RunResult
~~~

The public API validates the complete plan, execution
dependencies, and framework configuration before execution.

A rejected request does not invoke technical operations,
acquire execution timestamps, or invoke finalization.

The public run uses the framework's native clock and
execution-scoped operation executor.

Execution is synchronous and sequential. No implicit
parallelism, automatic retries, or background workers
are introduced.

`RunResult.Elapsed` covers the initiated scenario lifecycle
including ordinary scenario finalization.

Step and group durations retain their independent elapsed
intervals.

The public API preserves the established execution,
cancellation, and finalization error identities.

The public function does not recover operation or
finalizer panics.

## Declarative Plans

A plan declares a stable identity, a human-readable title,
an ordered step sequence, and optional finalization.

A step represents exactly one of:

- An executable operation.
- An ordered group of child steps.
- An explicitly skipped operation with a reason.

The following example declares and validates a plan.
Validation does not execute its operations.

~~~go
package example

import (
    "context"

    "github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
)

func validateExample() error {
    plan := framework.Plan{
        ID:    "example",
        Title: "Example acceptance",
        Steps: []framework.Step{
            {
                ID:    "preflight",
                Title: "Verify prerequisites",
                Operation: func(
                    ctx context.Context,
                    _ framework.Progress,
                ) error {
                    return ctx.Err()
                },
            },
            {
                ID:         "external-service",
                Title:      "External service",
                SkipReason: "No authorized endpoint configured",
            },
        },
    }

    return plan.Validate()
}
~~~

The example demonstrates composition only.
It does not establish a meaningful technical acceptance
check or execute an acceptance run.

### Plan Validation

The complete plan must be validated before execution.

Validation does not invoke operations, execute finalization,
mutate source plans, or retain shared execution state.

| Property | Limit |
| --- | --- |
| Identity length | 64 bytes |
| Title length | 256 bytes |
| Skip reason length | 512 bytes |
| Step nesting | 16 levels |
| Total steps | 1,024 |

Identities start with a lowercase ASCII letter and contain
lowercase ASCII letters, digits, or hyphens.

Consecutive or trailing hyphens are not permitted.

Step identities must be unique across the complete plan.

Presentation text must contain valid UTF-8 and must not
be blank or contain control or format characters.

Empty plans, empty groups, duplicate identities,
cyclic structures, and conflicting step definitions
are rejected.

Invalid plans are identified using `ErrInvalidPlan`
and `errors.Is`.

## Operation Integration

The current operation contract is:

~~~go
type Operation func(context.Context, Progress) error
~~~

An operation receives the execution context and an
execution-scoped progress interface.

The declared progress contract provides:

~~~go
type Progress interface {
    Wait(WaitObservation) error
    Resume() error
}
~~~

A wait observation contains a message and an optional
deadline. A zero deadline does not declare a wait budget.

Each operation invocation receives an independently owned
progress capability.

Framework-independent checks do not need to use this
capability.

### Operation Lifecycle and Progress

An executed operation initially enters the running state.

The progress capability implements the following contract:

| Operation | Required state | Resulting state |
| --- | --- | --- |
| `Wait(observation)` | Running | Waiting |
| `Resume()` | Waiting | Running |

Repeated wait and resume cycles are supported.

Wait messages must contain valid, nonblank UTF-8 text
without control or format characters and must not exceed
256 bytes.

An observation deadline is descriptive. It does not create,
extend, or replace an execution context deadline.

Operations must establish their own technical wait budgets
using the existing context and timeout contracts.

Successful completion requires the operation to have
resumed from its waiting state.

Failed or cancelled operations may terminate while waiting.

Invalid observations and transitions return
`ErrInvalidProgress`.

The first progress contract violation remains recorded.
Ignoring an observation error or subsequently resuming
does not allow the operation to pass.

Original technical errors remain available through
standard Go error inspection.

Progress observations are serialized within each operation.
Independent operations do not share progress state.

Completion waits for active synchronous progress delivery,
closes the progress capability, clears the active wait
observation, and releases its observer reference.

Subsequent calls return `ErrProgressClosed` without
modifying the completed progress state.

Progress does not initiate background workers, retries,
timers, or asynchronous execution.

Valid wait and resume transitions automatically produce
structured events when a reporter is configured.

Separate wait-duration aggregation and reporting adapters
remain subsequent development milestones.

The current execution timing includes time spent waiting
within the operation's total elapsed duration.

### Framework-independent Checks

Most acceptance operations should remain independent
of the framework.

A normal Go function is the preferred integration form:

~~~go
func VerifyConnectivity(ctx context.Context) error {
    // Execute the technical connectivity check.
    return ctx.Err()
}
~~~

Use `framework.Check()` to embed such functions into
declarative acceptance plans.

~~~go
framework.Step{
    ID:        "connectivity",
    Title:     "Verify connectivity",
    Operation: framework.Check(VerifyConnectivity),
}
~~~

The adapter executes the supplied function synchronously
and exactly once for each operation invocation.

Creating an adapter does not invoke its check.

The adapter preserves the original context and returned
error. It does not create deadlines, initiate retries,
generate progress observations, or start goroutines.

A nil check produces a nil operation. The declarative
plan validator rejects steps without executable content.

The adapter does not recover check panics.

Independent adapters retain no shared framework state.
Concurrent adapter reuse remains subject to the supplied
check's own concurrency contract.

The execution engine provides execution lifecycle,
timing, and failure classification independently
of the adapted check.

Future reporting adapters will provide observability
without requiring technical instrumentation.

Operations that possess additional wait or progress
information may use the explicit `Progress` interface.

Do not require framework imports for operations that
need only the standard context and error contract.

### Acceptance and Regression Tests

Ordinary Go unit and regression tests remain independent
of acceptance execution.

Technical acceptance operations should reside in normal
Go source files, with accompanying `_test.go` regression
files.

Acceptance scenarios compose the reusable technical
operations. Standard Go tests independently qualify them.

Do not embed testing framework state into production
acceptance operations.

## Result Model

The result model defines stable lifecycle states.

| State | Identity | Terminal |
| --- | --- | --- |
| Pending | `pending` | No |
| Running | `running` | No |
| Waiting | `waiting` | No |
| Passed | `passed` | Yes |
| Failed | `failed` | Yes |
| Cancelled | `cancelled` | Yes |
| Skipped | `skipped` | Yes |
| Not run | `not-run` | Yes |

Unknown states, including the zero value, are invalid.

The state contract exposes:

- `Valid()` for recognized state classification.
- `Terminal()` for terminal state classification.
- `CanTransitionTo()` for valid lifecycle transitions.

### Allowed Transitions

| Source | Permitted targets |
| --- | --- |
| Pending | Running, Skipped, Not run |
| Running | Waiting, Passed, Failed, Cancelled |
| Waiting | Running, Failed, Cancelled |
| Terminal state | None |

Waiting is nonterminal.

An operation must resume before successful completion.
A failed or cancelled operation cannot be reclassified
as skipped or successful.

### Step Results

`StepResult` describes an operation or group outcome.

It contains the step identity, lifecycle state, elapsed
duration, original error, optional skip reason, and
nested child results.

### Run Results

`RunResult` describes an overall acceptance execution.

It contains the plan identity, lifecycle state, elapsed
duration, ordered step results, and separately recorded
execution, reporting, and finalization errors.

`RunResult.Err()` combines these three error fields.

It preserves original error identities through the
standard `errors.Is` and `errors.As` contracts.

It returns nil when all three error fields are nil.

Error aggregation does not mutate the declared result,
derive lifecycle states, or traverse child results.

The sequential execution engine establishes an ordered
hierarchy of step and group outcomes and retains their
failure information.

Result values alone do not establish qualified acceptance.

## Sequential Execution

The internal sequential execution engine validates the
complete declarative plan before invoking an operation.

Its responsibilities include:

- Deterministic execution in declared order.
- Recursive execution of nested step groups.
- Explicit skip handling.
- Failure and cancellation propagation.
- Classification of remaining steps as not run.
- Hierarchical result aggregation.
- Independent result snapshots and execution state.

The engine delegates leaf execution to an internal
operation executor.

This framework-internal boundary separates plan traversal
from operation-specific execution lifecycle management.

Technical acceptance operations do not implement this
internal executor interface.

### Outcome Aggregation

| Condition | Outcome |
| --- | --- |
| Successful operation | Passed |
| Explicitly skipped operation | Skipped |
| Technical operation failure | Failed |
| Cancellation | Cancelled |
| Deadline exceeded | Failed |
| Operation returning nil after cancellation | Cancelled |
| Technical failure accompanied by cancellation | Failed |
| Operation not reached after interruption | Not run |

Groups derive their outcomes from executed child steps.

A group containing exclusively explicitly skipped steps
passes without executing technical operations. Its child
results remain skipped.

Scenarios retain responsibility for mandatory acceptance
requirements and the applicability of their checks.

A failed or cancelled step stops subsequent execution.
Remaining steps retain their declared hierarchy and
are classified as not run.

### Context and Error Preservation

The engine observes the supplied execution context before
subsequent steps and after leaf execution.

A successful operation return does not override an
observed context cancellation or deadline failure.

Cancellation and deadline identities remain available
through standard Go error inspection.

Concurrent technical and context failures are preserved
together. A deadline failure is classified as failed.

The engine introduces no new execution deadlines,
automatic retries, parallel execution, or background workers.

Cancellation remains cooperative. The engine cannot
forcibly interrupt a noncooperative operation.

### Execution Boundaries

The sequential engine is currently an internal component.

Its intermediate result does not establish a complete
acceptance run.

The internal operation executor supplies execution-scoped
progress and closes the capability when execution returns.

The internal scenario execution boundary integrates
sequential execution with controlled finalization.

The public run orchestrator integrates these qualified
components with complete execution and finalization timing.

Observed and unobserved executions share the same
sequential engine and finalization implementation.

The internal lifecycle observer automatically translates
execution transitions into structured events.

Public reporter configuration enables automatic lifecycle
observation without modifying technical operations.

The sequential execution engine does not directly invoke
scenario finalization or own external resources.

Independent executions do not share mutable framework
execution state or modify the declared plan.

Captured technical dependencies remain subject to their
own ownership and concurrency contracts.

## Execution Timing

The framework owns an injectable internal time source.

The native implementation obtains time through `time.Now()`
and preserves Go's monotonic clock readings where available.

The time source is supplied to each execution independently.
The framework does not maintain a mutable global clock.

Technical operations do not need to acquire or report
their execution timestamps.

### Duration Semantics

| Execution element | Elapsed duration |
| --- | --- |
| Public run | Execution and finalization duration |
| Internal sequential execution | Time spent executing the declared sequence |
| Executed operation | Complete invocation including waiting |
| Executed group | Traversal and execution of its child sequence |
| Failed operation or group | Duration until the failure outcome is established |
| Cancelled operation or group | Duration until the cancellation outcome is established |
| Explicitly skipped step | Zero |
| Step not reached | Zero |
| Invalid execution request | Zero |

Plan, execution dependency, and configuration validation
precede time acquisition.

An invalid plan, missing execution context, missing
operation executor, or missing clock interface is rejected
without entering timed execution.

Groups and the overall execution measure their own
elapsed intervals.

Their elapsed durations may include framework traversal
and result aggregation overhead.

Hierarchical durations must not be added together to
calculate overall execution time.

Skipped and unreached steps do not independently measure
execution durations. Their terminal events receive observation
timestamps when event publication is enabled.

A valid execution containing only skipped steps can still
have a nonzero overall traversal duration.

A zero duration is valid.

Negative clock differences are normalized to zero without
changing the technical execution outcome.

### Time Source Independence

The clock is descriptive and does not control execution.

Time acquisition does not:

- Establish or extend context deadlines.
- Initiate retries or create timers.
- Introduce sleeps or background workers.
- Change technical error and cancellation classification.
- Require framework imports in technical checks.

Injected clocks must implement the time source contract.
Independent executions may use independent clock instances.

Deterministic regression clocks allow explicit time
advancement without waiting for real elapsed time.

The clock abstraction currently remains framework-internal.

The internal sequential execution duration excludes
scenario finalization.

The public run duration includes both execution and
scenario finalization, together with their orchestration
overhead.

Observed execution includes synchronous reporting overhead
within the measured lifecycle intervals.

A completed subject's elapsed duration is established before
delivery of its terminal event. Consequently, the terminal
delivery duration is excluded from that subject's elapsed
duration but may contribute to an enclosing interval.

Separate waiting durations, logging, metrics, and trace
integration remain subsequent development milestones.

## Scenario Finalization

A scenario may declare an optional finalization operation
through the plan's `Finalize` field.

The finalization operation uses the following contract:

~~~go
type Finalizer func(context.Context) error
~~~

Technical scenarios retain ownership of their resources.
The framework controls when their finalization operation
is invoked.

### Finalization Lifecycle

The complete plan, execution dependencies, and applicable
finalization budget are validated before initiating
scenario execution.

A valid initiated scenario invokes its declared finalizer
exactly once after ordinary sequential execution returns.

This includes:

- Successful execution.
- Technical execution failure.
- Execution cancellation.
- Execution deadline failure.
- A valid scenario cancelled before its first operation.
- A valid scenario containing only skipped steps.

Invalid execution requests do not invoke operations
or finalization.

A scenario without a declared finalizer does not require
a finalization budget.

### Independent Cleanup Budget

A declared finalizer requires an explicit positive
finalization budget supplied by the scenario owner.

The public configuration declares this budget through
`Config.FinalizationBudget`.

The internal finalization boundary receives the validated
budget as a duration.

The budget begins when the independent cleanup context is
created, after synchronous delivery of the finalization-start
event when observation is enabled.

The framework preserves execution context values using
`context.WithoutCancel` and establishes the independent
cleanup deadline using `context.WithTimeout`.

Finalization does not inherit execution cancellation
or execution deadlines.

The framework releases the cleanup context when
finalization returns.

The framework does not invent a default resource cleanup
budget, initiate cleanup retries, or launch background
cleanup workers.

Cleanup cancellation is cooperative. A noncooperative
finalizer cannot be forcibly terminated by the framework.

### Finalization Outcomes

| Execution outcome | Finalization outcome | Overall result |
| --- | --- | --- |
| Passed | Passed | Passed |
| Passed | Failed | Failed |
| Failed | Passed | Failed |
| Failed | Failed | Failed |
| Cancelled | Passed | Cancelled |
| Cancelled | Failed | Failed |

Finalization failures remain independently available
through `RunResult.FinalizationError`.

A finalization failure does not replace the original
execution failure.

`RunResult.Err()` preserves the combined error identities
through standard Go error inspection.

A finalizer returning nil after its cleanup deadline has
expired does not establish successful finalization.

Finalization does not rewrite the outcomes of previously
executed steps.

### Finalization Scope

The finalization boundary is currently framework-internal.

Independent executions do not share framework-owned
finalization state.

Scenario-owned resources and callbacks remain subject to
their respective concurrency contracts.

The internal sequential result excludes finalization.
The public run result includes the finalization interval.

The sequential execution outcome is established before
finalization begins. Subsequent execution context
cancellation does not interrupt independent cleanup or
retroactively rewrite completed step outcomes.

The current finalization contract covers ordinary returns,
errors, cancellation, and deadline failures.

Panic recovery and guaranteed cleanup after panics are
not provided by this component.

Internal event delivery failures do not prevent initiated
scenario finalization.

Configured reporters also receive independently bounded
finalization and terminal lifecycle events.

## Declarative Configuration

The framework provides a typed public configuration.

~~~go
type Config struct {
    FinalizationBudget time.Duration
    Reporter           Reporter
    ReportingBudget    time.Duration
}
~~~

The zero configuration is valid for a plan without a
declared finalizer and without reporting.

Invalid configuration is reported through
`ErrInvalidConfig` and `RunResult.ExecutionError`.

Complete configuration validation precedes execution,
reporter invocation, and execution time acquisition.

### Finalization Configuration

Negative finalization budgets are invalid.

A plan with a declared finalizer requires a positive
finalization budget.

The finalization budget does not establish a deadline
for technical operations.

The framework does not provide an implicit finalization
budget.

### Reporter Configuration

The public reporter contract is:

~~~go
type Reporter func(context.Context, Event) error
~~~

A reporter receives structured lifecycle events through
synchronous callback invocation.

Both ordinary functions and method values can implement
the reporter contract without additional interface wrappers.

| Reporter | ReportingBudget | Valid |
| --- | --- | --- |
| Nil | Zero | Yes |
| Configured | Positive | Yes |
| Configured | Zero | No |
| Configured | Negative | No |
| Nil | Nonzero | No |

A configured reporter is mandatory for successful overall
acceptance.

Without a reporter, the framework retains its unobserved
execution behavior and does not acquire an execution
correlation identity.

For example, a scenario owner may configure its cleanup and
reporting budgets together with a caller-provided reporter:

~~~go
config := framework.Config{
    FinalizationBudget: 30 * time.Second,
    ReportingBudget:    5 * time.Second,
    Reporter:           reportEvent,
}

result := framework.Run(ctx, plan, config)
~~~

In this example, `reportEvent` is a caller-provided function
compatible with the public reporter contract.

The technical operations do not need to know about this
configuration or the selected reporter.

### Reporting Budgets and Contexts

The reporting budget applies independently to each event
delivery, not to the total execution duration.

Each delivery receives a context bounded by the configured
reporting budget.

| Event | Reporting context parent |
| --- | --- |
| Run started | Independent, preserving caller values |
| Step started | Execution context |
| Step waiting | Execution context |
| Step resumed | Execution context |
| Step completed | Independent, preserving caller values |
| Finalization started | Independent, preserving caller values |
| Finalization completed | Independent, preserving caller values |
| Run completed | Independent, preserving caller values |

Active step observations inherit execution cancellation
and applicable execution deadlines.

Lifecycle boundaries and finalization observations do not
inherit execution cancellation or deadlines. This permits
bounded completion reporting after cancelled execution.

Independent reporting contexts preserve caller context
values using `context.WithoutCancel`.

Every reporting context is released when its callback
returns.

The reporting budget does not change the execution context,
operation deadlines, or the independent finalization budget.

A returned reporting error retains its original identity.
A reporter returning nil after its reporting context has
expired does not establish successful delivery.

Cancellation or deadline expiration of an active mandatory
reporter is a reporting failure. The original execution
outcome remains independently available.

Reporting cancellation and deadlines remain cooperative.

The framework cannot forcibly interrupt an arbitrary
noncooperative reporter or blocking output writer.

No detached workers, implicit retries, or asynchronous
event queues are introduced to simulate reporter timeouts.

### Reporter Resource Ownership

The caller retains ownership of reporter resources.

The framework does not implicitly initialize, close, flush,
or dispose of caller-provided reporters.

A reporter callback may be reused across multiple executions
when its implementation supports the corresponding ownership
and concurrency requirements.

Events are serialized within one execution. Independent
executions do not share framework-owned publisher state.

A reporter shared between concurrent executions must provide
its own synchronization when required.

Reporter callbacks must not reenter active progress mutation
methods or wait for another transition of the same active
operation to complete.

### Configuration Boundaries

The intended additional configuration responsibilities
include:

- Console presentation and progress reporting.
- Structured logging policies.
- Metrics and tracing integration.
- Explicitly owned telemetry providers and sinks.
- Optional diagnostic exporters.

Consuming projects may obtain configuration from their
own declarative profiles.

The framework core does not depend on a specific project
profile format or configuration file location.

Acceptance step order remains a typed Go declaration,
not an interpreted command or workflow language.

## Structured Execution Events

The framework declares a generic execution event model
independent of console formatting, structured logging,
metrics, and tracing implementations.

An event describes an individual execution lifecycle
observation.

The acceptance result remains the canonical source of
technical outcome information.

### Event Kinds

| Event kind | Meaning |
| --- | --- |
| `run-started` | Initiated scenario execution |
| `run-completed` | Completed scenario outcome |
| `step-started` | Started operation or group |
| `step-waiting` | Operation observing a wait condition |
| `step-resumed` | Operation returned to its running state |
| `step-completed` | Terminal step outcome |
| `finalization-started` | Initiated scenario finalization |
| `finalization-completed` | Completed scenario finalization |

The event kind identifiers are stable string values.

### Event Data Contract

| Field | Responsibility |
| --- | --- |
| ExecutionID | Execution correlation identity |
| PlanID | Stable declared plan identity |
| Sequence | Positive execution-local event sequence |
| Kind | Stable event kind |
| StepID | Step identity for step events |
| ParentStepID | Optional parent step identity |
| Title | Human-readable event subject |
| State | Lifecycle state |
| Timestamp | Event observation time |
| Elapsed | Subject-local elapsed duration |
| Observation | Optional wait observation |
| SkipReason | Explicit skip reason |
| Failure | Bounded failure classification |

Execution identity and sequence jointly identify an event
within its execution.

Identity values follow the same bounded syntax as plan
and step identities.

Step events require a step identity and may include a
parent step identity.

An event cannot identify itself as its parent.

Run and finalization events do not carry step or parent
step identities.

### Event State Contract

| Event kind | Permitted states |
| --- | --- |
| Run started | Running |
| Run completed | Passed, Failed, Cancelled |
| Step started | Running |
| Step waiting | Waiting |
| Step resumed | Running |
| Step completed | Passed, Failed, Cancelled, Skipped, Not run |
| Finalization started | Running |
| Finalization completed | Passed, Failed |

Started events have zero elapsed duration.

Explicitly skipped and unreached steps have zero elapsed
duration.

A zero duration is valid for completed events.

Event timestamps must be nonzero. Elapsed durations
must not be negative.

A waiting event requires an observation message and
may include a descriptive deadline.

Other event kinds must not carry wait observations.

A descriptive deadline may be in the past, present, or
future relative to the observation timestamp.

Validation of an observation deadline does not establish
or alter an execution deadline.

Only skipped steps carry an explicit skip reason.

### Failure Classification

| Classification | Meaning |
| --- | --- |
| Empty | No diagnostic failure classification |
| Technical | Technical execution failure |
| Cancellation | Execution cancellation |
| Deadline | Deadline failure |
| Progress | Invalid operation progress |
| Finalization | Scenario finalization failure |
| Reporting | Reporting infrastructure failure |

Failed events require a recognized failure classification
other than cancellation.

Cancelled events require the cancellation classification.

Other lifecycle states do not carry a failure
classification.

The event contract validates permitted classifications.
The lifecycle observer maps execution and finalization
outcomes to their bounded diagnostic classifications.

Failure classes provide bounded diagnostic attributes.
They do not replace original technical errors in
`RunResult`.

### Validation and Information Boundaries

`Event.Validate()` checks an individual event without
modifying the event or execution state.

Invalid events are identified through `ErrInvalidEvent`
and standard Go error inspection.

The framework reuses its existing bounded identity
and presentation text validation.

| Property | Limit |
| --- | --- |
| Identity length | 64 bytes |
| Title length | 256 bytes |
| Wait message length | 256 bytes |
| Skip reason length | 512 bytes |

Presentation text must contain valid, nonblank UTF-8
without control or format characters.

Validation diagnostics do not reproduce rejected
event payloads.

Events contain no raw error objects, arbitrary error text,
dynamic attribute maps, or references to mutable execution
state.

Event values can be copied independently.

Text validation does not detect credentials or other
sensitive information in otherwise valid text.

Scenario declarations must use publishable titles,
wait messages, and skip reasons.

## Execution Event Publication

The internal event publisher owns the publication state
of one execution.

It completes individual lifecycle observations with
execution correlation information before validating and
delivering them to an explicitly supplied event sink.

The publisher introduces no background workers,
event queues, or external dependencies.

### Execution Identity

Execution identities use 128 bits of cryptographic
randomness obtained from the Go standard library.

The generated identity contains a `run-` prefix followed
by 32 lowercase hexadecimal characters.

Identity generation requires no global mutable sequence,
registry, or external UUID library.

Independent execution publishers retain independent
correlation identities and publication state.

### Publication Identity

Each publisher owns the following event fields:

- Execution identity.
- Plan identity.
- Execution-local sequence number.
- Observation timestamp.

Supplied observations must not override these fields.

Sequence numbers begin at one and increase after each
validated event is submitted to the sink.

Sequence exhaustion is rejected without wrapping.

The publisher uses its supplied execution clock to acquire
event timestamps.

Sequence ordering is independent of clock movement.
Actual observation timestamps are not rewritten to hide
backward clock movement.

### Stream Boundaries

The first published event must be `run-started`.

Subsequent run-start events are rejected.

A validated `run-completed` event closes the stream.

Further events are rejected after stream completion.

These boundaries protect the execution-level stream.
The publisher does not yet validate complete step
lifecycles or the declared plan hierarchy.

### Delivery and Failure Handling

Event delivery is synchronous and uses value snapshots.

Every completed event is validated before sink invocation.

Rejected observations do not consume sequence identities
or close the event stream.

An event consumes its sequence identity before its sink
is invoked.

If the sink returns an error, the original error remains
available to the caller.

A sink failure does not permit reuse of the consumed
sequence identity.

A failed terminal delivery attempt still closes the
event stream.

The publisher performs no implicit retries because a sink
may have partially processed an event before failing.

Reentrant publication from within an event sink is rejected.

Every publisher requires serialized calls from its execution
owner.

The publisher itself does not provide synchronization
for concurrent calls on the same instance.

Independent publishers may be used concurrently.

### Lifecycle Integration Scope

The event model, publisher, and lifecycle integration are
independently qualified framework components.

Observed and unobserved execution use the same orchestration,
sequential execution, operation progress, and finalization
components.

The public reporter contract adapts configured callbacks to
the internal event sink and enables automatic lifecycle
publication through the existing execution API.

Invalid execution requests produce no lifecycle events.

Execution identity acquisition failure prevents observed
execution from being initiated and is retained as a reporting
error.

A nil reporter retains the established unobserved execution
behavior without acquiring an execution correlation identity.

### Automatic Lifecycle Ordering

On ordinary execution completion, each declared step receives
one terminal event publication attempt.

| Subject | Event sequence |
| --- | --- |
| Run | Started, completed |
| Executed operation | Started, optional wait and resume cycles, completed |
| Executed group | Started, child lifecycle events, completed |
| Explicitly skipped step | Completed with skipped state |
| Unreached step or group | Completed with not-run state |
| Declared finalizer | Started, completed |

Executed groups enclose their child lifecycle events.

Unreached hierarchies produce terminal events in declared
preorder, retaining their parent relationships.

Skipped and unreached steps do not produce artificial
started events.

A valid scenario cancelled before its first operation still
produces run-start and run-completion events, terminal
not-run events for its declared steps, and the lifecycle
events of its finalizer when present.

No finalization events are generated without a declared
finalizer.

~~~mermaid
sequenceDiagram
    participant R as Run orchestrator
    participant E as Sequential engine
    participant O as Technical operation
    participant F as Finalizer
    participant P as Event publisher
    R->>P: run-started
    R->>E: Execute declared plan
    E->>P: step-started (group)
    E->>P: step-started (operation)
    E->>O: Invoke operation
    O->>P: step-waiting via Progress
    O->>P: step-resumed via Progress
    O-->>E: Technical outcome
    E->>P: step-completed (operation)
    E->>P: step-completed (skipped)
    E->>P: step-completed (group)
    E-->>R: Sequential result
    R->>P: finalization-started
    R->>F: Invoke finalizer
    F-->>R: Finalization outcome
    R->>P: finalization-completed
    R->>P: run-completed
~~~

Technical operations supply no direct event publication code.
Only operations requiring additional wait information use
the optional progress capability.

### Progress Ownership and Serialization

Progress transitions and their synchronous event deliveries
are serialized within the active operation.

A condition variable coordinates logical delivery ownership.
Framework mutexes are released before invoking external
reporter callbacks.

Operation completion waits for active progress delivery
before closing the capability.

Invalid and late progress observations do not produce
lifecycle transition events.

Closing the progress capability releases its observer
reference.

A reporter must not reenter the same operation's progress
mutation methods during synchronous delivery.

~~~mermaid
sequenceDiagram
    participant O as Operation
    participant P as Progress capability
    participant R as Public reporter
    O->>P: Wait or Resume
    P->>P: Acquire logical delivery ownership
    P->>P: Update protected progress state
    Note over P: Release framework mutexes
    P->>R: Report bounded context and event
    R-->>P: Callback result
    P->>P: Release logical delivery ownership
    P-->>O: Transition result
~~~

The framework introduces no event workers, asynchronous
delivery queues, or implicit parallel operation execution.

### Reporting Failure Isolation

Event publication does not replace technical execution
or finalization outcomes.

If a reporter returns an error or its delivery context
fails, execution retains the first reporting failure in
`RunResult.ReporterError` while continuing ordinary
technical execution and finalization, subject to the
established execution context contract.

Further lifecycle publication attempts remain permitted
until the terminal run event is submitted.

A reporting failure prevents a successful overall result
without changing previously established step outcomes.

The first reporting failure is retained to avoid an
unbounded accumulated reporting error history.

No implicit publication retries are performed.

If delivery of `run-completed` itself fails, the canonical
run result is marked failed. The terminal event is not
repeated or retrospectively changed.

The canonical result remains authoritative when an attempted
event delivery fails.

### Lifecycle Failure Classification

| Subject | Classification priority |
| --- | --- |
| Cancelled step | Cancellation |
| Failed step | Deadline, progress, technical |
| Failed finalization | Deadline, finalization |
| Failed run | Finalization outcome, reporting, execution outcome |

Failure classifications are diagnostic summaries and do not
replace independently preserved execution, reporting, and
finalization error identities.

The lifecycle contract covers ordinary returns, technical
errors, cancellation, deadline failure, and returned sink
errors.

Operation, finalizer, and reporter panics are not recovered
by the current execution contract.

The plain text console reporter implements the public
reporter contract without modifying execution behavior.

Interactive console reporting and optional observability
adapters remain subsequent implementation milestones.

## Batteries-included Observability

The framework establishes a validated structured
execution event contract, an execution-scoped publication
component, automatic lifecycle observations, and a public
reporter configuration.

The self-contained [console reporter](console/README.md)
provides the first concrete reporting adapter.

It implements durable noninteractive output with bounded
presentation state and explicit output ownership.

Planned additional framework-provided adapters include:

- Native interactive console rendering.
- Structured logging using go-logx.
- OpenTelemetry metrics.
- OpenTelemetry traces with parent-child relationships.

Ordinary technical operations should not need explicit
instrumentation to obtain lifecycle observability.

Metrics must use bounded attribute cardinality.

Credentials, unrestricted errors, private configuration,
and endpoint addresses must not become metric attributes
or unrestricted diagnostic output.

External telemetry transmission must remain disabled
unless explicitly configured.

The execution core remains independent of observability
libraries.

Optional diagnostics must not replace mandatory
acceptance reporting or qualified technical evidence.

## Reuse and Ownership

The framework is retained within the current repository
while its generic contracts are independently qualified
through concrete acceptance scenarios.

Reuse must preserve:

- Framework-owned execution and reporting lifecycles.
- Scenario-owned technical resources and dependencies.
- Independent technical component qualification.
- Bounded cancellation and finalization contracts.
- Explicit sink, provider, and exporter ownership.

The Go `internal` package boundary intentionally remains
in place during initial development.

Reuse by another repository currently requires relocating
or copying the qualified framework module and adapting its
Go import path.

A standalone Go module may be considered after practical
reuse contracts have been established.

## Qualification

Execute the framework package regressions independently:

~~~bash
just test-dev ./internal/acceptance/framework
~~~

Execute fresh race-enabled package regressions:

~~~bash
GOTOOLCHAIN=local go test \
    -mod=readonly \
    -race \
    -count=1 \
    ./internal/acceptance/framework
~~~

Use the repository's declarative qualification runner for
independent RED, GREEN, Boundary, and final milestone
qualification.

See the
[qualification runner documentation](../../../tools/qualification/README.md).

Framework component qualification does not replace actual
Windows, Hyper-V, and Linux guest system acceptance.
