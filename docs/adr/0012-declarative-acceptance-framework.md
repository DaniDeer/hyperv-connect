# ADR-0012: Declarative Acceptance Framework

## Status

Accepted on 2026-12-30.

## Context

The native acceptance implementation established in
[ADR-0011](0011-native-acceptance-cli.md) provides independently
qualified technical components and native host, guest, and
offline verification handlers.

Actual system qualification demonstrated that successful
intermediate acceptance phases were not sufficiently visible
to the operator.

Long-running observations, interactive authorization, recovery,
and coordinated shutdown lacked a consistent progress model.

Technical components are already modularized, but domain-specific
acceptance sequencing remains closely coupled to handler
orchestration and resource management.

Future acceptance requirements include additional scenarios,
resource capacity configurations, concurrent workloads, and
potential multi-VM qualification.

The architecture should support these extensions without
requiring changes to generic execution infrastructure.

The framework should also be suitable for later reuse in
other projects.

## Considered Alternatives

- Add progress output directly to the existing handlers.
- Introduce independent execution frameworks for each role.
- Adopt a general-purpose external workflow engine.
- Introduce a shared declarative acceptance framework in Go.

Direct handler instrumentation would improve visibility but
retain the coupling of acceptance sequencing and execution
mechanisms.

Independent role-specific frameworks would duplicate execution,
result, cancellation, and reporting contracts.

A general-purpose external workflow engine would introduce
additional dependencies and generic execution capabilities
that are not required by the current acceptance scope.

A shared typed Go framework permits deterministic composition,
independent qualification, and incremental migration.

## Decision

Introduce a reusable acceptance framework within the existing
repository.

Separate acceptance scenarios, generic execution infrastructure,
reporting adapters, and technical components.

Preserve the currently qualified technical component contracts
and actual system acceptance requirements.

Do not change the production connector architecture as part
of this refinement.

## Architecture Boundaries

```mermaid
flowchart TD
    CLI["Acceptance CLI"] --> SCENARIO["Acceptance Scenarios"]
    CLI --> CONSOLE["Console Reporter"]
    SCENARIO --> FRAMEWORK["Acceptance Framework"]
    SCENARIO --> COMPONENTS["Technical Components"]
    CONSOLE --> FRAMEWORK
    COMPONENTS --> PLATFORM["Platform and External Systems"]
    FRAMEWORK --> STANDARD["Go Standard Library"]
```

### Framework

Place the generic framework under
`internal/acceptance/framework`.

The framework owns:

- Declarative plan and step contracts.
- Plan validation and execution ordering.
- Generic step and run lifecycle.
- Structured execution events.
- Generic result classification.
- Timing and cancellation propagation.
- Reporter coordination.
- Explicit finalization integration.

The framework must not import project-specific acceptance
profiles, host and guest components, network probes,
receipt protocols, or production connector packages.

Use the Go standard library for the framework core.

### Scenario Layer

Place application-specific acceptance scenarios under
`internal/acceptance/scenario`.

Provide independently composed host, guest, and offline
verification scenarios.

Scenarios own:

- Selection of the applicable acceptance plan.
- Domain-specific acceptance sequencing.
- Typed technical dependencies.
- Phase-specific acceptance requirements.
- Domain-specific resource ownership.
- Evidence publication and receipt coordination.

Scenarios may depend on the framework and technical
components.

Technical components must not depend on scenarios or generic
console reporting.

Expose narrow technical component contracts only when necessary
for the scenario migration.

### Reporting Layer

Place native console reporting adapters under
`internal/acceptance/framework/console`.

Reporters depend on the generic framework event and result
contracts.

Reporters must not implement domain-specific acceptance checks,
modify acceptance evidence, or establish successful qualification.

The framework must not require a terminal to execute a plan.

### Existing Technical Components

Retain the independently qualified technical components,
including network probes, managed services, process control,
artifact validation, evidence, receipts, shutdown state,
operator IO, and profile validation.

Do not duplicate these capabilities in the framework.

Do not prematurely relocate implementation files solely to
establish a preferred directory layout.

Migrate responsibilities incrementally at qualified boundaries.

## Declarative Plan Contract

Represent acceptance scenarios through typed Go declarations.

Do not introduce a separate executable YAML workflow language,
runtime command discovery, or arbitrary shell evaluation.

A plan declares:

- A stable plan identity and human-readable title.
- An ordered sequence of steps.
- Optional composed step groups.
- Explicitly applicable or intentionally skipped operations.
- An explicit scenario finalization contract where necessary.

A step declares:

- A stable step identity.
- A human-readable title.
- An executable operation or an ordered group of child steps.
- Explicit applicability information where required.

A leaf operation receives the execution context and an
execution-scoped progress interface.

A group contains child steps and derives its result from
their outcomes.

A group must not also contain a leaf operation.

An explicitly skipped step requires a reason and must
not execute an operation.

Select mode-specific steps during scenario composition.
Mandatory acceptance requirements must not be bypassed
through generic skip functionality.

Validate the complete plan before invoking any operation.

Reject missing identities, duplicate step identities, invalid
step definitions, empty executable groups, and unsupported
plan structures.

Plan validation must use bounded traversal and reject cyclic
or excessively nested compositions.

The concrete limits are established during framework contract
qualification.

Execution must not mutate the caller's plan.

Independently constructed or reused plans must not introduce
shared mutable framework execution state.

Scenario operations retain responsibility for the ownership and
concurrency requirements of their captured dependencies.

## Execution Contract

Execute steps sequentially in declared order.

Support nested groups without introducing implicit parallelism.

Do not introduce automatic retries, automatic rollback,
dependency scheduling, or execution reordering.

Existing technical retry contracts remain the responsibility
of their owning operations.

Stop executing subsequent mandatory operations after failure
or cancellation.

Mark remaining unexecuted steps explicitly as not run.

A failed operation must not be reclassified as skipped.

Preserve the original operation error and relevant context
failure information.

The framework must not convert failed or inconclusive domain
observations into successful acceptance results.

Use typed scenario state and explicit dependency injection.

Do not introduce an untyped execution-state map, global
service locator, or mutable process-wide execution registry.

## Step Lifecycle

```mermaid
stateDiagram-v2
    [*] --> Pending
    Pending --> Running
    Pending --> Skipped
    Pending --> NotRun
    Running --> Waiting
    Waiting --> Running
    Running --> Passed
    Running --> Failed
    Running --> Cancelled
    Waiting --> Failed
    Waiting --> Cancelled
    Passed --> [*]
    Failed --> [*]
    Cancelled --> [*]
    Skipped --> [*]
    NotRun --> [*]
```

| State | Meaning |
| --- | --- |
| Pending | Declared but not yet started |
| Running | Operation executing |
| Waiting | Operation observing a dependency or condition |
| Passed | All applicable operation requirements satisfied |
| Failed | Operation or mandatory execution infrastructure failed |
| Cancelled | Execution interrupted by cancellation |
| Skipped | Explicitly inapplicable operation |
| Not run | Operation not reached after interruption or failure |

Waiting is nonterminal.

Each executed leaf has exactly one terminal result.

Terminal results cannot transition back to active states.

Group results depend on child outcomes and must not hide a
failed or cancelled mandatory operation.

A deadline failure is not a successful wait completion.

The overall run cannot pass if a mandatory operation failed,
was cancelled, or was not executed.

Explicitly skipped optional steps do not independently
invalidate an otherwise successful run.

## Timing and Cancellation

Preserve the established context and timeout contracts of the
technical components.

The framework must not silently add or extend acceptance
deadlines.

An operation receives the caller's execution context and may
derive its existing operation-specific bounded contexts.

Progress observations must not change the underlying timeout.

Report elapsed execution time using a monotonic time source
where available.

Use an injectable time abstraction for deterministic
qualification of timing and progress behavior.

Do not display a percentage for an observation that has
no measurable completion ratio.

Display a maximum wait duration only when it represents an
actual established deadline or operation budget.

A still-running operation is not evidence that forward
progress has occurred.

Cancellation must propagate cooperatively to running
operations and reporting infrastructure.

Do not claim that arbitrary noncooperative callbacks can be
forcibly interrupted by a Go context.

## Resource Ownership and Finalization

Technical components and scenarios retain explicit ownership
of processes, services, sockets, and evidence resources.

A generic step result does not transfer resource ownership.

A scenario may declare an explicit finalization operation.

Finalization executes once after an initiated run, including
ordinary execution failure, cancellation, or reporter failure.

Validate the plan before transferring resource ownership to
the execution lifecycle.

Finalization must be invoked before establishing the final
successful run result.

Finalization must not inherit an already cancelled execution
context as its cleanup deadline.

Use the existing independently bounded cleanup contracts of
the scenario and its owned resources.

The framework must not invent a replacement resource cleanup
budget or introduce unbounded background cleanup workers.

Finalization failures remain separately identifiable and are
preserved together with the original execution failure.

Successful cleanup must not convert failed acceptance into
successful acceptance.

Required domain-specific cleanup, evidence publication, and
receipt ordering remain explicit scenario responsibilities.

Preserve the independent host and guest shutdown ownership
and receipt correlation contracts established by ADR-0011.

## Structured Execution Events

Define a generic execution event contract independent of
console formatting.

Events identify:

- The execution and plan.
- The step and its parent where applicable.
- The event kind and execution state.
- The elapsed duration.
- An optional declared wait observation.
- An optional classified terminal result.

Preserve event ordering within one execution.

Terminal outcomes must not be emitted more than once for the
same step.

Reporter output must not become the source of acceptance
truth.

The result model remains independent of presentation.

Use stable event identifiers suitable for future structured
reporting adapters.

Do not introduce an additional persistent report format
until its requirements are defined.

Do not expose raw private command arguments, configuration
contents, credentials, or unrestricted error chains in
operator-facing progress output.

Preserve underlying error identities internally.

## Reporter Contract

Support execution without a reporter and with independently
implemented reporting adapters.

A reporter receives structured observations and does not
execute or repeat acceptance operations.

Serialize reporting for one execution.

Do not hold framework execution locks while invoking externally
supplied reporter callbacks.

Reporter failures are infrastructure failures and must remain
distinct from domain-specific acceptance failures.

Do not silently discard reporter failures or report successful
overall acceptance after a mandatory reporting failure.

Resources must still be finalized and original operation
failures preserved.

Reporter implementations must honor documented bounded
execution and cancellation requirements.

Do not assume arbitrary blocking output writers can be
cancelled by a context.

Do not introduce unbounded event queues or detached workers
to conceal a blocked reporter.

Independent framework executions must not share mutable
reporter state unless explicitly coordinated by their owner.

## Optional Observability Integration

The framework may provide structured logging and
OpenTelemetry integration where concrete acceptance
requirements justify their use.

Retain the generic execution event contract as the source
of framework execution observations.

Use independent reporting and observability adapters
rather than embedding project-specific diagnostic
behavior into step execution.

```mermaid
flowchart TD
    CORE["Acceptance Framework Core"] --> EVENTS["Execution Events"]
    EVENTS --> CONSOLE["Console Reporter"]
    EVENTS --> LOGGING["go-logx Adapter"]
    EVENTS --> TELEMETRY["OpenTelemetry Adapter"]
    TELEMETRY --> METRICS["Metrics"]
    TELEMETRY --> TRACES["Traces"]
```

### Structured Logging

Prefer the existing qualified go-logx library when
structured framework logging provides practical value.

Framework logs may record execution lifecycle events,
step transitions, bounded wait observations, and
classified failure diagnostics.

Do not duplicate production connector logging or replace
independent acceptance evidence with diagnostic logs.

Use injected logging dependencies and preserve explicit
logger and sink ownership.

### Metrics and Traces

OpenTelemetry adapters may expose:

- Execution and step durations.
- Classified execution outcomes.
- Wait and cancellation observations.
- Parent and child step trace relationships.

Use bounded metric attribute cardinality.

Do not use unique execution identities, arbitrary error text,
credentials, or endpoint addresses as metric attributes.

Correlate individual executions through appropriate
structured logs and traces rather than unbounded metric
dimensions.

Use explicitly supplied telemetry providers.

Do not install process-global providers or exporters from
the framework.

Do not enable external telemetry transmission by default.

### Dependency and Failure Boundaries

Keep go-logx and OpenTelemetry dependencies within their
respective optional adapters.

The generic framework core remains independent of specific
logging and telemetry implementations.

Do not require observability adapters for normal acceptance
execution.

Distinguish optional diagnostic delivery from mandatory
acceptance reporting and evidence publication.

Optional observability failures must remain observable
without falsifying the underlying acceptance result.

Mandatory reporting failures retain the generic reporting
failure contract.

Qualify adapter lifecycle, error handling, privacy,
resource ownership, and concurrency independently.

Avoid introducing unnecessary dependencies or duplicate
observability workers.

## Native Console Reporting

Support Linux and Windows terminal environments.

Provide an interactive terminal renderer and a durable
noninteractive output mode.

Select native console capabilities through qualified
platform-specific adapters.

Do not assume that terminal control sequences are supported
on every output stream.

An interactive renderer may display:

- Completed and pending steps.
- The current operation.
- Animated waiting indicators.
- Elapsed execution time.
- Established wait budgets.
- Classified failures and a final summary.

Noninteractive output uses ordinary complete lines without
terminal redraw control sequences.

Long-running waits may produce bounded periodic progress
observations without flooding the output.

Animations are presentation-only and must not alter
operation execution or retry behavior.

Any renderer worker is explicitly owned, cancellable,
and joined before the reporting lifecycle completes.

The renderer must not leave residual workers after
execution or cancellation.

### Console Stream Ownership

Reserve canonical receipt output for the established
receipt protocol.

Render ordinary acceptance progress on the diagnostic
output stream.

Preserve existing native CLI help behavior, canonical receipt
format, operator input, and machine-readable evidence.

Coordinate terminal display with interactive authorization
and receipt input.

Suspend and clear active redraw regions before operator input
or protocol output.

Do not consume operator input from a progress reporter.

Do not modify receipt text, prefix receipt lines with visual
indicators, or interleave redraw operations with receipt
publication.

Resume progress reporting only after the interactive operation
has completed or been cancelled.

Keep progress reporting independent from host structured logs,
guest evidence, and TAP reports.

## Scenario Migration

Migrate existing scenarios incrementally.

Begin with native host acceptance, followed by guest acceptance
and offline verification.

Preserve typed profile configuration and mode selection.

Expose the complete applicable scenario sequence from an
identifiable composition entry point.

Extract domain-specific steps without duplicating technical
implementation.

Maintain behavioral equivalence with the qualified native
handlers throughout migration.

Preserve resource ownership and error propagation during
every migration stage.

Do not change required TAP checks, evidence filenames,
receipt timing, process exit semantics, or accepted network
policy as a consequence of framework integration.

Offline verification remains read-only.

## Qualification Strategy

Apply independent behavioral RED, GREEN, and supplementary
Boundary qualification to each framework component.

Preserve original RED regressions through implementation.

Qualify the framework independently of hyperv-connect
technical components.

Required qualification includes:

- Valid and invalid declarative plans.
- Deterministic execution and nested group composition.
- Ordered execution events and terminal result uniqueness.
- Failure and cancellation propagation.
- Explicit skip and not-run classification.
- Finalization and combined failure preservation.
- Timing boundaries and deterministic clock behavior.
- Reporter errors and output ownership.
- Interactive and noninteractive rendering.
- Coordination with operator input and canonical receipts.
- Independent or concurrent execution isolation.
- Complete worker termination.
- Native Linux and Windows compatibility.

Use deterministic synchronization instead of arbitrary sleeps
wherever possible.

Retain the existing technical component and integration
regressions during scenario migration.

Repeat race-enabled execution qualification and canonical
code, infrastructure, and documentation checks.

Statement coverage supplements behavioral qualification but
does not replace it.

Require actual standard and capacity system acceptance and
independent offline verification before legacy tooling
retirement.

## Incremental Development and Qualification

Retain the independent RED, GREEN, and Boundary methodology.

Use targeted regression execution during each individual
development phase.

### RED Phase

Establish independent behavioral regressions.

Confirm that the intended behavior is not yet implemented
and that relevant negative controls retain their existing
behavior.

Record the original regression identity.

Do not require a complete repository qualification for
every individual RED phase.

### GREEN Phase

Implement the minimum coherent production contract.

Execute the original regressions without weakening their
behavioral requirements.

Use focused race-enabled qualification of the affected
implementation and its immediate dependencies.

### Boundary Phase

Supplement independent regressions with relevant edge cases,
resource ownership, cancellation, error propagation, and
contract isolation checks.

Execute focused repeated and race-enabled regressions.

Do not repeat unrelated complete qualification gates solely
because a new supplementary boundary test was added.

### Development Milestone Completion

Define small, coherent development milestones representing
independently meaningful implementation contracts.

A milestone may contain several related RED, GREEN, and
Boundary cycles.

At milestone completion, execute the complete applicable
qualification once, including:

- Complete acceptance component regressions.
- Race-enabled qualification.
- Native and Windows compatibility.
- Canonical code and formatting checks.
- Infrastructure and documentation qualification as applicable.
- Protected regression and component identities.
- Exact change scope and repository integrity.

Investigate and correct any qualification failure before
establishing the milestone.

Record the complete qualification evidence.

Commit each successfully qualified development milestone
as an independently reviewable source revision.

Do not accumulate unrelated implementation milestones into
one large source commit.

A completed focused regression phase does not independently
establish complete milestone qualification.

This methodology reduces redundant execution without
weakening the behavioral, platform, or quality requirements
of completed milestones.

## Portability and Future Reuse

Keep the framework implementation within the current
repository until its contracts are qualified through
concrete scenarios.

Avoid hyperv-connect-specific terminology and dependencies
in generic framework APIs.

A future standalone module may be considered after practical
reuse requirements have been established.

Do not create a new repository, publish an independent API,
or introduce speculative extension mechanisms as part of
the initial implementation.

## Non-Goals

The initial framework does not establish:

- A distributed workflow engine.
- Arbitrary task discovery or shell execution.
- Persistent workflow scheduling or resumable execution.
- Implicit parallel step execution.
- A plugin marketplace or remote execution service.
- New production connector capabilities.
- Relaxed system qualification requirements.

Future capabilities require independent architectural
consideration and explicit acceptance contracts.

## Consequences

Acceptance procedures become independently identifiable,
readable, and extensible.

Generic execution and progress reporting can be qualified
without requiring Hyper-V or external network access.

Technical components remain independently reusable.

Scenario migration introduces additional development effort
before actual system acceptance resumes.

The existing qualified production behavior and strict
acceptance contracts remain unchanged.

This architectural refinement does not establish successful
actual system acceptance or production readiness.
