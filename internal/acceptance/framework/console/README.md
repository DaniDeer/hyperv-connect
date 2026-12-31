# Acceptance Console Reporter

A self-contained console reporting adapter for the declarative
acceptance framework.

The reporter translates structured framework lifecycle events
into durable, human-readable diagnostic output.

It does not implement technical acceptance operations,
determine acceptance success, or modify evidence protocols.

See the [acceptance framework documentation](../README.md)
and [ADR-0012](../../../../docs/adr/0012-declarative-acceptance-framework.md).

## Current Capabilities

- Explicit caller-owned output configuration.
- Synchronous structured event reporting.
- Hierarchical step presentation.
- Execution identity and sequence validation.
- Operation, wait, resume, and completion observations.
- Elapsed execution durations.
- Declared wait observations and deadlines.
- Explicit skip and not-run outcomes.
- Bounded failure classifications.
- Independent finalization observations.
- Output failure propagation.
- Bounded presentation state.

The current implementation uses plain text without terminal
redraw control sequences.

Interactive rendering, terminal capability detection,
and animated progress remain subsequent milestones.

## Architecture

~~~mermaid
flowchart TD
    FRAMEWORK[Acceptance Framework] --> EVENT[Structured Event]
    EVENT --> REPORTER[Console Reporter]
    CONFIG[Typed Configuration] --> REPORTER
    REPORTER --> STATE[Execution Presentation State]
    STATE --> RENDERER[Plain Text Renderer]
    RENDERER --> OUTPUT[Caller-owned Diagnostic Output]
~~~

| Component | Responsibility |
| --- | --- |
| `config.go` | Output dependency validation |
| `reporter.go` | Event stream and presentation ownership |
| `renderer.go` | Deterministic plain text rendering |

The package uses the Go standard library and the public
acceptance framework event contract.

The framework core does not depend on the console package.

## Configuration

~~~go
type Config struct {
    Output io.Writer
}
~~~

`Output` must be explicitly supplied.

Nil and typed-nil output dependencies are rejected using
`ErrInvalidConfig`.

Construction does not write output, acquire terminal
resources, or start background workers.

The output stream remains owned by the caller.

## Integration

Create one console reporter for each acceptance execution
and supply its `Report` method through the framework's
declarative configuration.

~~~go
package example

import (
    "context"
    "io"
    "time"

    "github.com/DaniDeer/hyperv-connect/internal/acceptance/framework"
    "github.com/DaniDeer/hyperv-connect/internal/acceptance/framework/console"
)

func execute(
    ctx context.Context,
    plan framework.Plan,
    output io.Writer,
) (framework.RunResult, error) {
    reporter, err := console.New(console.Config{
        Output: output,
    })
    if err != nil {
        return framework.RunResult{}, err
    }

    result := framework.Run(ctx, plan, framework.Config{
        Reporter:           reporter.Report,
        ReportingBudget:    5 * time.Second,
        FinalizationBudget: 30 * time.Second,
    })

    return result, result.Err()
}
~~~

The example accepts an existing declarative acceptance plan.

Its cleanup and reporting budgets are illustrative.
Scenario owners must select budgets appropriate to their
technical resources and reporting requirements.

Native command integration should supply the diagnostic
output stream, normally `os.Stderr`, rather than the
canonical receipt output stream.

Technical acceptance operations do not need to import the
console package.

## Public API

~~~go
func New(config Config) (*Reporter, error)

func (r *Reporter) Report(
    ctx context.Context,
    event framework.Event,
) error
~~~

The reporter is compatible with `framework.Reporter`.

A reporter instance owns the presentation state of one
execution.

Calls must be serialized by the execution owner.
The framework's public reporter orchestration already
provides this guarantee for each execution.

Independent executions require independent console reporter
instances.

Callers sharing an output writer across executions retain
responsibility for synchronization and stream coordination.

## Plain Text Output

The following example illustrates a successful execution
with a nested group and an observed wait.

~~~text
RUN STARTED plan=example execution=run-example title="Example acceptance"
  STEP STARTED id=group title="Acceptance group"
    STEP STARTED id=check title="Check dependency"
    STEP WAITING id=check title="Check dependency" elapsed=1s message="Await dependency" deadline=2030-01-01T00:01:00Z
    STEP RESUMED id=check title="Check dependency" elapsed=2s
    STEP PASSED id=check title="Check dependency" elapsed=3s
  STEP PASSED id=group title="Acceptance group" elapsed=3s
FINALIZATION STARTED title="Finalize scenario"
FINALIZATION PASSED title="Finalize scenario" elapsed=1s
RUN PASSED plan=example execution=run-example title="Example acceptance" elapsed=4s
~~~

The example is illustrative and does not represent native
acceptance evidence.

Each accepted event produces one complete output line
when delivery succeeds.

Step indentation follows declared parent relationships.

Titles, wait messages, and skip reasons are quoted to
preserve output line boundaries.

The plain text renderer does not generate ANSI control
sequences, terminal redraw instructions, or fabricated
completion percentages.

Wait deadlines are displayed only when explicitly present
in the structured event.

Declared deadlines use UTC RFC 3339 formatting.
An expired observation deadline is not rewritten or
interpreted as a new technical execution deadline.

Elapsed durations are obtained from framework events.
The console renderer does not independently measure
technical execution duration.

This diagnostic representation is not a persistent
acceptance evidence or receipt format.

## Stream Integrity

The first event must be a run-start event with sequence
number one.

Subsequent events must preserve the execution and plan
identities and advance the sequence consecutively.

Individual events are validated using the framework event
contract before changing presentation state.

The console reporter additionally validates:

- Initial step observations.
- Recognized parent relationships.
- Step identity and title consistency.
- Permitted step transitions.
- Duplicate terminal step rejection.
- Group completion with active children.
- Finalization lifecycle boundaries.
- Run completion with active presentation state.
- Rejection of further events after run completion.

Inconsistent stream observations return `ErrInvalidStream`.

Invalid individual events retain the framework's original
validation error identity.

Rejected observations do not advance the presentation
state or produce diagnostic output.

The reporter does not receive the complete declarative plan.
Its stream validation cannot establish complete plan
membership or technical acceptance correctness.

### Presentation Limits

| Resource | Limit |
| --- | --- |
| Tracked steps | 1,024 |
| Step hierarchy depth | 16 |
| Execution streams per reporter | 1 |

The step limits match the qualified declarative framework
plan contract.

Terminal step presentation state remains available until
the caller releases its reporter instance. This supports
parent relationship validation and duplicate rejection
without an unbounded event history.

The reporter does not retain every published event.

## Output Failure Handling

Accepted event identities are consumed before attempting
output delivery.

A writer failure does not invalidate the accepted
presentation transition or permit its output to be retried.

This allows subsequent completion and finalization
observations to remain deliverable.

Original writer errors are preserved.

Incomplete writes without a returned error are reported
as `io.ErrShortWrite`.

The framework retains mandatory reporter errors separately
from execution and finalization errors.

A cancelled reporting context prevents a new output write.
An already accepted presentation event remains consumed.

Context cancellation and output errors do not guarantee
that previously written bytes can be withdrawn.

The reporter cannot forcibly interrupt an arbitrary
blocking output writer.

## Resource Ownership

The caller retains ownership of the supplied output writer.

The console reporter does not implicitly:

- Close the writer.
- Flush caller-owned buffers.
- Modify terminal settings.
- Consume operator input.
- Start background workers.
- Acquire global output locks.
- Rewrite acceptance receipts.

No explicit reporter shutdown is required for the current
plain text implementation.

Interactive terminal resource ownership and renderer
shutdown will be defined with the interactive adapter.

## Qualification

Execute the console package regressions independently:

~~~bash
just test-dev ./internal/acceptance/framework/console
~~~

Execute the complete framework and console regression
packages with fresh race-enabled execution:

~~~bash
GOTOOLCHAIN=local go test \
    -mod=readonly \
    -race \
    -count=1 \
    ./internal/acceptance/framework/...
~~~

Use the repository's declarative qualification runner for
independent RED, GREEN, Boundary, and final qualification.

Component qualification and Windows cross-compilation
do not establish native terminal, Windows host, or
Hyper-V acceptance.
