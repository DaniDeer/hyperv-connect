# ADR-0011: Native Acceptance CLI

## Status

Accepted on 2026-12-23.

## Context

The existing native acceptance infrastructure combines
PowerShell, Python, and Bash implementations.

The accumulated orchestration, process ownership,
synchronization, evidence validation, and regression
requirements exceed the original script-oriented design.

Native qualification has exposed synchronization failures
during capacity readmission, managed recovery, and final
shutdown.

On source revision `3bb496d`, strict native host lifecycle
validation passed, but the guest shutdown probe timed out
and did not produce its completion receipt.

The complete native acceptance therefore remains open.

The migration must preserve the lifecycle and resource
contracts established in [ADR-0009](0009-runtime-lifecycle-accounting.md)
and [ADR-0010](0010-runtime-resource-capacity.md).

## Considered Alternatives

- Continue extending the existing script infrastructure.
- Retain scripts and replace individual probes with Go.
- Implement independent platform-specific test applications.
- Implement a shared native Go acceptance CLI.

Continuing the existing design preserves interpreter
and orchestration complexity.

Independent applications risk duplicating protocol,
configuration, and evidence-validation contracts.

A shared Go implementation permits common typed contracts
while isolating platform-specific resource acquisition.

## Decision

Implement a native acceptance CLI using the existing
pinned Go and Nix toolchain.

The CLI is separate from the production connector.

Provide host, guest, and offline verification modes.

Use the Go standard library and existing dependencies
where suitable. New dependencies require separate
technical justification.

Use strictly validated declarative profiles rather than
executable shell configuration.

Keep platform-specific lifecycle operations isolated
from shared orchestration and evidence validation.

### Component Architecture

```mermaid
flowchart TD
    CLI["hyperv-connect-acceptance"] --> HOST["host"]
    CLI --> GUEST["guest"]
    CLI --> VERIFY["verify"]

    HOST --> CORE["Acceptance Orchestration"]
    GUEST --> CORE
    VERIFY --> EVIDENCE["Evidence Validation"]

    CORE --> CONFIG["Typed Configuration"]
    CORE --> EVIDENCE
    CORE --> PROBES["Network Probes"]
    CORE --> LIFECYCLE["Lifecycle Management"]

    LIFECYCLE --> WINDOWS["Windows Process Control"]
    LIFECYCLE --> LINUX["Linux Service Control"]

    EVIDENCE --> REPORTS["TAP / JSON Evidence"]
```

### Acceptance State Machine

```mermaid
stateDiagram-v2
    [*] --> Preflight
    Preflight --> InitialConnectivity
    InitialConnectivity --> Capacity: Capacity mode
    InitialConnectivity --> Recovery: Standard mode
    Capacity --> Recovery
    Recovery --> RecoveredConnectivity
    RecoveredConnectivity --> Shutdown
    Shutdown --> FinalVerification
    FinalVerification --> Completed
    Completed --> [*]
    Preflight --> Failed: Validation failure
    InitialConnectivity --> Failed: Probe failure
    Capacity --> Failed: Capacity failure
    Recovery --> Failed: Recovery failure
    RecoveredConnectivity --> Failed: Probe failure
    Shutdown --> Failed: Lifecycle failure
    FinalVerification --> Failed: Evidence failure
    Failed --> Cleanup
    Cleanup --> [*]
```

The state diagram represents the logical acceptance
sequence. Host and guest maintain independently owned
local state and exchange validated synchronization
evidence.

Failure cleanup does not change a failed acceptance
into a successful result.

### Lifecycle and Resource Ownership

Use explicit state transitions and bounded operations.

Each acquired resource has one responsible owner.

Cancellation triggers bounded cleanup. Cleanup failures
remain visible and prevent successful qualification.

Preserve independently observed host process termination.
The orchestrator must not substitute its own exit status
for the actual connector process exit status.

### Shutdown Synchronization

```mermaid
sequenceDiagram
    participant H as Windows Acceptance CLI
    participant G as NixOS Acceptance CLI

    G->>H: Validated active TCP/UDP flow evidence
    H->>H: Confirm active runtime metrics
    H->>H: Initiate controlled host shutdown
    H->>H: Validate flow cancellation, cleanup, and exit
    H->>G: Nonce-bound host shutdown evidence
    G->>G: Verify transport interruption
    G->>G: Explicitly release owned sockets
    G->>G: Stop guest service and verify state
    G->>H: Validated guest completion evidence
    H->>H: Qualify complete acceptance
```

The successful shutdown sequence is shown above.
Missing or invalid evidence takes the failure and
bounded cleanup path.

Separate host-side flow termination, guest-side transport
loss observation, and guest-owned socket release.

The shutdown protocol requires:

1. Fresh inactive host baseline evidence.
2. Guest TCP and UDP admission and validated DNS transfer.
3. Correlated active host forwarding evidence.
4. Controlled host shutdown.
5. Validated host cleanup and independent process exit.
6. Guest observation of transport unavailability.
7. Explicit release of guest-owned probe sockets.
8. Successful managed guest service termination.
9. Correlation of the final host and guest evidence.

Host-side success requires both structured logging sinks,
final zero-active metrics, and an independent exit report.

Guest transport loss must be observed before stopping
the guest service. Locally induced network loss does not
independently satisfy this requirement.

A missing TCP EOF is not itself proof of transport loss
or successful shutdown. Explicit local socket release
must not depend exclusively on observing remote TCP EOF.

Use run-bound synchronization receipts. Preserve bounded
operator interaction without adding network listeners.

A receipt correlates acceptance phases; it is not an
authentication mechanism or independent proof of a
runtime event.

Missing, malformed, stale, inconsistent, or late evidence
invalidates acceptance.

The concrete receipt format and timeout contract require
deterministic regression qualification.

### Host Shutdown State Machine

```mermaid
stateDiagram-v2
    [*] --> AwaitInactiveBaseline
    AwaitInactiveBaseline --> AwaitGuestReady: Baseline verified
    AwaitGuestReady --> AwaitActiveEvidence: Receipt accepted
    AwaitActiveEvidence --> AwaitShutdownRequest: Active flows verified
    AwaitShutdownRequest --> AwaitHostExit: Controlled shutdown
    AwaitHostExit --> AwaitGuestCompletion: Host evidence verified
    AwaitGuestCompletion --> FinalVerification: Receipt accepted
    FinalVerification --> Completed: All evidence validated
    Completed --> [*]
```

### Guest Shutdown State Machine

```mermaid
stateDiagram-v2
    [*] --> AwaitAuthorization
    AwaitAuthorization --> AdmitFlows: Authorization accepted
    AdmitFlows --> AwaitHostShutdown: TCP and UDP validated
    AwaitHostShutdown --> VerifyTransportLoss: Host receipt accepted
    VerifyTransportLoss --> ReleaseSockets: Interruption observed
    ReleaseSockets --> StopService: Socket release verified
    StopService --> Completed: Service state verified
    Completed --> [*]
```

The diagrams show successful transitions.

Any failed operation, invalid transition, timeout, or
cancellation invalidates the run and triggers bounded
cleanup.

Host and guest own separate local state machines.

Guest completion represents local success only.
The host establishes complete acceptance after validating
and correlating the final evidence from both sides.

### Shutdown Receipt Contract

| Message | Direction | Required evidence |
| --- | --- | --- |
| `SHUTDOWN-AUTHORIZED` | Host to guest | Fresh inactive baseline |
| `SHUTDOWN-READY` | Guest to host | Admitted TCP and UDP flows and validated DNS exchange |
| `HOST-STOPPED` | Host to guest | Verified host shutdown, cleanup, and independent process exit |
| `GUEST-ACCEPTED` | Guest to host | Observed transport loss, released sockets, and successful service termination |

All receipts are bound to the current acceptance run.

The `HOST-STOPPED` receipt provides an explicit
synchronization boundary before guest resource release.

It does not replace independent guest observation
of transport unavailability.

Each receipt is valid only in its expected local state.
Unexpected ordering and repeated receipts invalidate
the run.

The concrete serialization, validation, and timeout
parameters are defined and tested during implementation.

Terminal success and failure states cannot be converted
into another acceptance outcome. Cleanup remains
required independently of the final result.

### Receipt Wire Format

```mermaid
flowchart TD
    INPUT["Operator input"] --> PARSE["Receipt Parser"]
    PARSE --> VALIDATE["Structural Validation"]
    VALIDATE --> CORRELATE["Run and Evidence Correlation"]
    CORRELATE --> EVENT["Validated Shutdown Event"]
    EVENT --> MACHINE["Shutdown State Machine"]
    PARSE -->|Invalid format| FAILED["Acceptance failed"]
    VALIDATE -->|Invalid fields| FAILED
    CORRELATE -->|Mismatch| FAILED
    MACHINE -->|Invalid transition| FAILED
```

Receipts use a versioned, canonical ASCII line format.

```text
HVC1 SHUTDOWN-AUTHORIZED <run-id>
HVC1 SHUTDOWN-READY <run-id> <sent> <received> <sent-bytes> <received-bytes>
HVC1 HOST-STOPPED <run-id> <console-sha256>
HVC1 GUEST-ACCEPTED <run-id> <console-sha256> <sent> <received> <sent-bytes> <received-bytes>
```

| Field | Contract |
| --- | --- |
| Version | Exact value HVC1 |
| Run identifier | 32 lowercase hexadecimal characters, nonzero |
| Console hash | 64 lowercase hexadecimal SHA256 characters |
| Transfer counters | Positive canonical decimal integers, at most signed 64-bit maximum |
| Field separator | Exactly one ASCII space |
| Maximum line length | 256 bytes |

The host generates the run identifier using 128 bits
from a cryptographically secure random source.

Unavailable or incomplete entropy and all-zero
identifiers are rejected without fallback.

The guest reports counters for completed and validated
DNS request-response exchanges. The sent and received
datagram counters therefore match.

The readiness receipt requires exactly one completed
exchange.

Host evidence correlation separately accounts for the
existing bounded in-flight transfer tolerance.

The host completion receipt identifies the independently
verified closed console log by its SHA256 digest.

The guest completion receipt repeats this digest so
the host can correlate both completion messages.

Parsing and serialization reject noncanonical fields,
unknown message types, irrelevant fields, and malformed
or oversized input.

Parse errors return no partially accepted receipt and
do not expose untrusted input.

The parser and receipt correlation are stateless.

Correlation validates receipt structure, expected kind,
run identity, matching completion hashes, and
nondecreasing transfer counters.

Receipt correlation does not authenticate the sender
or independently establish the reported runtime events.

Receipt ordering and replay rejection are enforced by
the shutdown state machine and its orchestration
integration.

### Evidence and Security

Preserve source identity, artifact integrity, structured
runtime evidence, protocol-specific counters, and actual
process exit status.

Preserve machine-readable TAP and JSON reports.

Keep local configurations and sensitive evidence outside
the public repository.

Retain strict dependency diagnostic classification and
runtime-scoped lifecycle correlation.

Never accept a failed network probe as successful
communication merely because a retry was attempted.

Do not modify production network policy, resource limits,
or organizational security controls for acceptance.

### Migration and Compatibility

Existing scripts and their regressions remain the
reference implementation during migration.

Inventory and preserve their positive and negative
behavioral contracts.

Qualify standard and capacity modes independently.

Historical evidence remains associated with the source
revision, artifacts, and validator that produced it.

Performance and resource-observation tooling remains
available until equivalent functionality is qualified.

Do not remove legacy tools before their required
functions have a qualified replacement.

### Qualification

Require deterministic positive and negative regressions,
race-enabled tests, applicable Windows and Linux builds,
canonical quality gates, and hosted CI validation.

Native Windows/Hyper-V standard and capacity acceptance
remain mandatory for the integrated qualification.

A successful partial component or host-only result does
not constitute complete native acceptance.

## Consequences

The acceptance implementation gains shared typed
configuration, evidence, lifecycle, and orchestration
contracts.

The migration requires a period of coexistence with the
existing reference tools.

Platform-specific process and service control remain
necessary and require native qualification.

Production networking behavior and resource configuration
remain unchanged by the tooling migration.

The separate acceptance tooling is not a production
runtime dependency.
