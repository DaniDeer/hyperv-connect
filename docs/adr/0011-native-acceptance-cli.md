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

### CLI and Configuration Architecture

```mermaid
flowchart TD
    HOST["host profile"] --> CLIHOST["host command"]
    GUEST["guest profile"] --> CLIGUEST["guest command"]
    VERIFY["verify profile"] --> CLIVERIFY["verify command"]

    CLIHOST --> VALIDATION["Typed Profile Validation"]
    CLIGUEST --> VALIDATION
    CLIVERIFY --> VALIDATION

    VALIDATION --> HOSTCORE["Host Orchestration"]
    VALIDATION --> GUESTCORE["Guest Orchestration"]
    VALIDATION --> EVIDENCE["Offline Evidence Verification"]

    HOSTCORE --> CONNECTOR["Production Host Connector"]
    PRODUCTION["Production Connector Configuration"] --> CONNECTOR

    GUESTCORE --> SERVICE["Managed Guest Service"]
    EVIDENCE --> REPORTS["Host and Guest Evidence"]
```

Acceptance profiles describe test execution and qualification.

Production connector configuration remains independently
owned and validated by the existing production
configuration implementation.

Acceptance tooling must not introduce an alternative
production policy, connection, telemetry, or resource
configuration implementation.

### Command Line Contract

```mermaid
flowchart TD
    INPUT["Command Line"] --> PARSE["Argument Validation"]
    PARSE --> HELP["Static Help"]
    PARSE --> PROFILE["Profile Loading"]
    PROFILE --> VALIDATE["Profile Validation"]
    VALIDATE --> DISPATCH["Command Dispatch"]

    DISPATCH --> HOST["host"]
    DISPATCH --> GUEST["guest"]
    DISPATCH --> VERIFY["verify"]

    PARSE -->|Invalid arguments| REJECT["Rejected"]
    PROFILE -->|Read failure| REJECT
    VALIDATE -->|Invalid profile| REJECT
```

The executable provides the following commands:

```text
hyperv-connect-acceptance host --profile PATH
hyperv-connect-acceptance guest --profile PATH
hyperv-connect-acceptance verify --profile PATH
```

Each execution command requires exactly one explicit
profile path.

Root and command-specific help are available through
the standard help options.

Help output is static and requires neither profile
loading nor runtime resource acquisition.

Reject unknown commands, unknown options, repeated
profile options, missing profile paths, and unexpected
positional arguments.

Argument parsing must not acquire logging, networking,
process, service, or telemetry resources.

Parser diagnostics must not expose arbitrary argument
values.

Do not provide implicit profile discovery, executable
configuration, or environment-based configuration
overrides.

The acceptance mode is selected exclusively by the
validated profile.

### Command Exit Contract

| Exit code | Meaning |
| --- | --- |
| 0 | Successful operation or help |
| 1 | Acceptance, evidence, lifecycle, or runtime failure |
| 2 | Invalid invocation or invalid profile |

A successful guest command represents local guest
acceptance, not integrated host and guest qualification.

The independently observed connector process exit status
remains part of the structured runtime evidence.

The acceptance command exit status must not replace it.

Missing evidence, cancellation, timeout, and cleanup
failure prevent successful acceptance.

### Profile Structure

```mermaid
flowchart TD
    PROFILE["Versioned Acceptance Profile"]
    PROFILE --> VERSION["schemaVersion"]
    PROFILE --> ROLE["role"]
    PROFILE --> MODE["mode"]
    PROFILE --> SETTINGS["Role-specific Settings"]

    SETTINGS --> HOST["host"]
    SETTINGS --> GUEST["guest"]
    SETTINGS --> VERIFY["verify"]
```

Each profile is a standalone YAML document with a
required schema version, role, acceptance mode, and
exactly one corresponding role-specific settings section.

| Field | Contract |
| --- | --- |
| schemaVersion | Integer, initially version 1 |
| role | host, guest, or verify |
| mode | standard or capacity |
| host | Required exclusively for host profiles |
| guest | Required exclusively for guest profiles |
| verify | Required exclusively for verification profiles |

The selected command and profile role must agree.

Configuration from one role must not be interpreted
as configuration for another role.

A verification profile must not cause process acquisition,
network probes, or managed service operations.

Run identifiers and runtime evidence are generated or
received through their respective runtime contracts.
They are not static profile defaults.

### Profile Validation

```mermaid
flowchart TD
    INPUT["Profile Input"] --> BOUNDS["Bounded Read"]
    BOUNDS --> STRUCTURE["YAML Structure Validation"]
    STRUCTURE --> DECODE["Strict Typed Decoding"]
    DECODE --> VERSION["Schema Version Validation"]
    VERSION --> ROLE["Role and Command Validation"]
    ROLE --> MODE["Mode Validation"]
    MODE --> SEMANTIC["Role-specific Semantic Validation"]
    SEMANTIC --> VALID["Validated Profile"]

    BOUNDS -->|Oversized input| REJECT["Rejected"]
    STRUCTURE -->|Invalid structure| REJECT
    DECODE -->|Invalid fields| REJECT
    VERSION -->|Unsupported version| REJECT
    ROLE -->|Role mismatch| REJECT
    MODE -->|Unsupported mode| REJECT
    SEMANTIC -->|Invalid settings| REJECT
```

Use the existing pinned YAML dependency.

The maximum profile size is 64 KiB.

The maximum validated YAML nesting depth is 16,
counting the root mapping as depth one.

Restrict YAML nodes to mappings, sequences, strings,
and integers required by the profile schema.

Mapping keys must be nonempty strings.
Validate the YAML node structure before typed decoding.

Require exactly one YAML document with a mapping root.

Reject unknown fields, duplicate mapping keys, explicit
null values, aliases, anchors, merge keys, unsupported
tags, and invalid field types.

Required fields must be explicitly present.

Do not silently populate required acceptance settings
with environment-specific defaults.

Return no partially validated profile on failure.

Do not expose raw profile contents, arbitrary scalar
values, or sensitive paths in user-facing diagnostics.

Environment-specific profiles remain outside the
public repository.

All profile validation must complete before runtime
resource acquisition.

### Role-specific Profile Contracts

```mermaid
flowchart TD
    PROFILE["Versioned Profile"]
    PROFILE --> COMMON["Common Configuration"]
    PROFILE --> HOST["Host Configuration"]
    PROFILE --> GUEST["Guest Configuration"]
    PROFILE --> VERIFY["Verification Configuration"]

    HOST --> ARTIFACTS["Acceptance Artifacts"]
    HOST --> REVISION["Expected Source Revision"]
    HOST --> PRODUCTION["Production Configuration Reference"]
    HOST --> HOSTEVIDENCE["Host Evidence Settings"]

    GUEST --> NETWORK["Managed Network"]
    GUEST --> PROBES["Network Probes"]
    GUEST --> GUESTEVIDENCE["Guest Evidence Directory"]

    VERIFY --> INPUTS["Artifact and Evidence Directories"]
    VERIFY --> IDENTITY["Expected Source Revision"]
```

Role-specific settings are exclusively owned by their
corresponding profile types.

All documented profile fields are required unless a
subsequent contract explicitly identifies them as optional.

The declared YAML representation is converted into
validated typed configuration before runtime dispatch.

Use standard library address, prefix, endpoint, and
duration types where applicable.

### Host Profile

```yaml
schemaVersion: 1
role: host
mode: standard

host:
  artifactDirectory: "./artifacts"
  expectedRevision: "0123456789abcdef0123456789abcdef01234567"
  productionConfig: config.local.yaml
  evidence:
    consoleLog: host-acceptance.log
    fileLog: host-managed.jsonl
```

The artifact directory identifies the local acceptance
package and its required integrity metadata.

The expected revision must contain exactly 40 hexadecimal
characters and must match the validated build metadata.

Require the expected artifact manifest and build metadata.

Preserve verification of required artifact membership,
artifact integrity, source revision, and clean source state.

The production configuration reference identifies the
existing connector configuration.

The production configuration and evidence filenames must
be safe local filenames within the artifact directory.

Reject path separators, trailing dots, reserved Windows
device names, and conflicting filenames.

Local filenames are restricted to ASCII letters, digits,
dots, underscores, and hyphens.

The first character must be an ASCII letter or digit.

The maximum local filename length is 255 ASCII characters,
including derived evidence filenames.

Filename collision detection must preserve Windows
case-insensitive filename semantics.

Validate configured and derived evidence filenames
against each other and known fixed artifact filenames.

Complete collision validation against actual manifest
membership remains part of runtime preflight.

The production file logging destination must agree with
the expected file log during runtime preflight.

Preserve separate console and file evidence, regression
reports, acceptance reports, and independent process
exit evidence.

Existing output artifacts must not be overwritten.

The host profile does not select arbitrary executable
programs, shell commands, or production policy overrides.

### Guest Profile

```yaml
schemaVersion: 1
role: guest
mode: standard

guest:
  reportDirectory: "./guest-acceptance"
  network:
    interface: hvconnect0
    address: "192.168.127.2/24"
    gateway:
      address: "192.168.127.1"
      name: gateway.hyperv-connect.test
  probes:
    dns:
      fqdn: server.example.test
      expectedIPv4: "192.0.2.10"
      expectedRCode: 3
    tcp:
      allowed:
        - "192.0.2.10:8080"
        - "192.0.2.20:9090"
      denied: "192.0.2.53:53"
    udp:
      echo: "192.168.127.1:9000"
      allowed: "192.0.2.54:53"
      denied: "192.0.2.53:53"
```

The guest report directory must be fresh when acceptance
starts.

Create guest evidence with appropriately restricted
local access permissions.

Preserve the following network validation contracts:

- Interface names contain between 1 and 15 permitted
  ASCII characters.
- The first interface character is an ASCII letter,
  digit, or underscore.
- Subsequent interface characters may additionally
  contain dots and hyphens.
- Guest addresses use canonical IPv4 CIDR notation.
- Preserve the guest interface address rather than
  replacing it with the masked network address.
- The gateway belongs to the guest prefix and differs
  from the guest address.
- Guest, gateway, and expected DNS addresses must not
  be unspecified or multicast addresses.
- DNS names use valid ASCII DNS labels with at most
  63 characters per label and 253 characters in total,
  excluding an optional trailing root dot.
- Endpoints contain an IPv4 address and a port in the
  range 1 through 65535.
- Exactly two distinct authorized TCP endpoints are
  required, preserving their declared order.
- The denied TCP endpoint differs from both authorized
  TCP endpoints.
- The denied UDP endpoint differs from the authorized
  UDP endpoint.
- The DNS response code is an integer from 0 through 15.

The expected DNS response code applies to the upstream
DNS test for the fixed acceptance query name
example.invalid.

It does not replace the expected IPv4 answer of the
configured DNS resolution test.

The managed service remains hyperv-connect.service.

Do not expose arbitrary service names, lifecycle commands,
privilege escalation commands, or executable scripts
through the guest profile.

### Verification Profile

```yaml
schemaVersion: 1
role: verify
mode: standard

verify:
  artifactDirectory: "./artifacts"
  hostEvidenceDirectory: "./host-evidence"
  guestEvidenceDirectory: "./guest-evidence"
  expectedRevision: "0123456789abcdef0123456789abcdef01234567"
```

```mermaid
flowchart TD
    PROFILE["Verification Profile"]

    PROFILE --> ARTIFACTS["Artifact Manifest"]
    PROFILE --> REVISION["Expected Source Revision"]
    PROFILE --> HOST["Host Evidence"]
    PROFILE --> GUEST["Guest Evidence"]

    ARTIFACTS --> INTEGRITY["Artifact Integrity"]
    REVISION --> IDENTITY["Source Identity"]
    HOST --> HOSTCHECK["Host Evidence Validation"]
    GUEST --> GUESTCHECK["Guest Evidence Validation"]

    INTEGRITY --> CORRELATE["Integrated Evidence Correlation"]
    IDENTITY --> CORRELATE
    HOSTCHECK --> CORRELATE
    GUESTCHECK --> CORRELATE

    CORRELATE --> RESULT["Qualification Result"]
```

Verification consumes existing artifacts and evidence.

It validates the expected source revision, acceptance mode,
artifact integrity, runtime identity, lifecycle evidence,
and host and guest evidence correlation.

The expected revision is not derived implicitly from
untrusted evidence.

Verification does not start processes, modify managed
services, perform network probes, or modify its inputs.

Missing, inconsistent, incomplete, or invalid evidence
prevents successful qualification.

The concrete evidence file schemas and required evidence
membership are qualified with the typed evidence
implementation.

### Profile Path Contract

Resolve relative directory settings against the directory
containing the selected profile.

Absolute directory settings are supported.

Use native platform filesystem semantics.

Resolve directory settings lexically without filesystem
access or symbolic link resolution.

Reject ambiguous Windows drive-relative and root-relative
directory settings.

The supplied decoding base directory must be absolute.

Reject empty paths and control characters.

Do not expand environment variables, shell expressions,
or home directory expressions.

Profile decoding does not create directories or open
referenced artifacts.

Filesystem-dependent checks occur during the respective
command preflight before runtime resource acquisition.

Preserve independent production configuration path
semantics.

### Profile File Loading

Select an explicit local regular file.

Reject directories, symbolic links as the final path
component, and unsupported special file types.

Acquire the profile file read-only.

Linux acquisition uses nonblocking and no-follow
open flags.

Validate the acquired file type and compare the file
identity with the initially selected file.

Release each acquired file exactly once.

Read, validation, and close failures invalidate profile
loading and return no partially accepted profile.

Preserve error classification without exposing raw
filesystem diagnostics.

The selected profile path belongs to the local operator.

Profile loading does not establish a filesystem sandbox
or protect against arbitrary concurrent modification
of an operator-controlled file.

### Acceptance Timing Policy

```mermaid
flowchart TD
    ORCHESTRATOR["Acceptance Orchestration"]
    POLICY["Internal Timing Policy"]

    POLICY --> PROBES["Network Probe Bounds"]
    POLICY --> LIFECYCLE["Lifecycle Bounds"]
    POLICY --> RECEIPTS["Synchronization Bounds"]
    POLICY --> CLEANUP["Cleanup Bounds"]

    ORCHESTRATOR --> PROBES
    ORCHESTRATOR --> LIFECYCLE
    ORCHESTRATOR --> RECEIPTS
    ORCHESTRATOR --> CLEANUP
```

Acceptance profiles do not initially expose arbitrary
timeout, retry, polling, keepalive, or cleanup settings.

Preserve the established reference timing contracts.

| Operation | Reference value |
| --- | --- |
| Network probe timeout | 5s |
| UDP idle timeout | 60s |
| UDP idle grace period | 5s |
| TCP admission release timeout | 10s |
| TCP admission maximum attempts | 8 |
| Capacity snapshot grace | 12s |
| Managed recovery timeout | 120s |
| Shutdown authorization timeout | 300s |
| Held flow timeout | 600s |
| Shutdown keepalive interval | 15s |

These values are reference requirements and do not replace
component-specific timing qualification.

Internal typed timing policies permit deterministic
testing without exposing unrestricted operator overrides.

The concrete timing, cancellation, retry, and cleanup
contracts are defined and qualified with their respective
probe, lifecycle, and orchestration implementations.

### Native Acceptance Package Boundaries

```mermaid
flowchart TD
    COMMAND["cmd/acceptance"]

    COMMAND --> CLI["internal/acceptance/cli"]
    COMMAND --> PROFILE["internal/acceptance/profile"]
    COMMAND --> ORCHESTRATOR["internal/acceptance/orchestrator"]

    ORCHESTRATOR --> PROFILE
    ORCHESTRATOR --> RECEIPT["internal/acceptance/receipt"]

    CLI --> STANDARD["Go Standard Library"]
    PROFILE --> STANDARD
    PROFILE --> YAML["Existing YAML Dependency"]
```

The command package owns process-level composition and
command dispatch.

The CLI package owns argument parsing and static help.
It does not load profiles or acquire runtime resources.

The profile package owns bounded loading, structural
decoding, semantic validation, and typed configuration.

The orchestrator consumes validated configuration and
coordinates the respective acceptance operations.

Preserve the existing independent receipt codec and
receipt correlation contracts.

Do not create placeholder implementations for future
evidence, probe, or lifecycle components.

### Argument Parser Interface

The argument parser accepts an argument slice without
the executable name.

```go
func Parse(args []string) (Invocation, error)
```

A successful invocation represents either static help
or exactly one execution command with a profile path.

Recognize the host, guest, and verify execution commands.

Support the profile option using either a separate value
or the explicit equals-sign form.

Support root and command-specific help through -h and
--help.

Help cannot be combined with execution arguments.

Reject empty commands, missing profile values, repeated
profile options, unsupported options, and extra arguments.

Return a zero invocation and sanitized sentinel error
for invalid arguments.

Argument parsing must not mutate the caller's argument
slice or acquire external resources.

### Profile Loading Interface

```go
func Load(path string, expectedRole Role) (Profile, error)

func Decode(
    reader io.Reader,
    baseDirectory string,
    expectedRole Role,
) (Profile, error)
```

Loading and decoding share the same bounded validation
contract.

Decoding operates on the supplied reader and absolute
base directory without opening referenced artifacts.

Validated configuration values have independent ownership
and must not expose shared mutable configuration state.

The base directory is used for resolving relative
profile directory settings.

Runtime dispatch consumes validated profiles only.

### Shared Components and Test Reuse

```mermaid
flowchart TD
    HOST["Production Host"]
    ACCEPTANCE["Acceptance CLI"]
    HOSTTEST["Production Tests"]
    ACCEPTANCETEST["Acceptance Tests"]

    HOST --> SHARED["Shared Internal Components"]
    ACCEPTANCE --> SHARED

    COMPONENTTEST["Component Unit Tests"] --> SHARED

    HOSTTEST --> HOST
    ACCEPTANCETEST --> ACCEPTANCE

    HOSTTEST --> FIXTURES["Shared Test Fixtures"]
    ACCEPTANCETEST --> FIXTURES
    COMPONENTTEST --> FIXTURES
```

Reuse existing qualified production components when their
public contracts satisfy acceptance requirements.

Do not duplicate production configuration compilation,
network policy compilation, or operational settings
validation in acceptance tooling.

Use the existing production configuration implementation
during acceptance preflight.

Keep acceptance profile validation independent of
production configuration schema validation.

Extract shared functionality into focused internal
packages when multiple consumers require the same
semantic contract.

Do not introduce generic abstractions solely because
implementation details appear similar.

Preserve application-specific validation, diagnostics,
resource ownership, and configuration contracts.

Production components must not depend on acceptance
orchestration or test-only helper packages.

Keep shared component unit tests with their respective
implementations.

Extract reusable test fixtures and helpers into focused
internal test packages when multiple test suites require
the same supporting functionality.

Application-specific integration tests remain responsible
for qualifying their respective component composition.

Independent acceptance evidence must establish actual
production runtime behavior.

Shared production functions must not become the sole
oracle for determining expected acceptance results.

Treat shared YAML-processing mechanisms and common
network validation primitives as extraction candidates
where their contracts demonstrably agree.

Qualify behavior-preserving production refactoring
separately before replacing existing implementations.

Preserve the current native acceptance implementation
scope and avoid unrelated refactoring.

### Command Runner and Role Dispatch

```mermaid
flowchart TD
    MAIN["Executable Composition Root"] --> RUN["Command Runner"]

    RUN --> CLI["CLI Argument Contract"]
    CLI -->|Help| HELP["Static Help Output"]
    CLI -->|Invalid invocation| INVALID["Exit 2"]

    CLI -->|Execution| LOAD["Profile Loader"]
    LOAD -->|Invalid profile| INVALID
    LOAD -->|Validated profile| DISPATCH["Typed Role Dispatch"]
    LOAD -->|Unexpected failure| FAILURE["Exit 1"]

    DISPATCH --> HOST["Host Handler"]
    DISPATCH --> GUEST["Guest Handler"]
    DISPATCH --> VERIFY["Verify Handler"]

    HOST --> RESULT["Handler Result"]
    GUEST --> RESULT
    VERIFY --> RESULT

    RESULT -->|Success| SUCCESS["Exit 0"]
    RESULT -->|Failure| FAILURE
    HELP -->|Success| SUCCESS
    HELP -->|Output failure| FAILURE
```

The executable composition root is owned by the
`cmd/acceptance` package.

The command runner composes existing acceptance
components without duplicating their validation or
runtime responsibilities.

Provide command dependencies explicitly.

Do not acquire production logging, networking,
process, telemetry, or managed service resources
during argument parsing or static help processing.

The command runner receives an execution context,
command arguments, output writers, a profile loader,
and role-specific execution handlers.

Do not use mutable package-level dependencies for
command execution.

Keep argument parsing and profile validation owned by
their existing qualified internal packages.

### Role-specific Handler Contract

```mermaid
flowchart TD
    PROFILE["Validated Profile"] --> ROLE["Validated Role"]

    ROLE --> HOSTPROFILE["Host Profile and Mode"]
    ROLE --> GUESTPROFILE["Guest Profile and Mode"]
    ROLE --> VERIFYPROFILE["Verify Profile and Mode"]

    HOSTPROFILE --> HOST["Host Execution Handler"]
    GUESTPROFILE --> GUEST["Guest Execution Handler"]
    VERIFYPROFILE --> VERIFY["Offline Verification Handler"]
```

Each execution handler receives the execution context,
validated acceptance mode, and its corresponding typed
role-specific profile.

Do not expose another role's configuration to an
execution handler.

Invoke exactly one execution handler for each valid
execution request.

Do not invoke an execution handler for help requests,
invalid arguments, invalid profiles, or requests
cancelled before dispatch.

A missing or unavailable execution handler represents
an execution failure.

An inconsistent profile loader result represents an
internal execution failure and must not reach a
role-specific handler.

The command runner does not implement host process
management, guest service management, network probes,
or evidence verification.

These responsibilities remain owned by their
respective acceptance components.

### Command Execution and Failure Semantics

```mermaid
flowchart TD
    START["Command Invocation"] --> PARSE["Parse Arguments"]

    PARSE -->|Invalid| INVALID["Exit 2"]
    PARSE -->|Help| HELP["Write Static Help"]
    HELP -->|Success| SUCCESS["Exit 0"]
    HELP -->|Failure| FAILURE["Exit 1"]

    PARSE -->|Execution| CONTEXT["Check Cancellation"]
    CONTEXT -->|Cancelled| FAILURE
    CONTEXT -->|Active| PROFILE["Load and Validate Profile"]

    PROFILE -->|Invalid profile| INVALID
    PROFILE -->|Unexpected failure| FAILURE
    PROFILE -->|Valid| PREFLIGHT["Validate Dispatch Preconditions"]

    PREFLIGHT -->|Unavailable or cancelled| FAILURE
    PREFLIGHT -->|Ready| EXECUTE["Execute Selected Handler"]

    EXECUTE -->|Failure| FAILURE
    EXECUTE -->|Success| COMPLETE["Check Completion Context"]

    COMPLETE -->|Cancelled| FAILURE
    COMPLETE -->|Active| SUCCESS
```

Preserve the documented command exit contract.

Classify invalid command arguments and invalid
acceptance profiles as invocation failures.

Classify unexpected component failures, unavailable
handlers, cancellation, and output failures as
execution failures.

Do not expose arbitrary underlying error messages,
profile values, command argument values, or sensitive
filesystem paths in command-level diagnostics.

Write static help to standard output.

Write command-level failure diagnostics to standard
error.

Do not terminate the process from the command runner
or a role-specific execution handler.

Process exit is owned exclusively by the executable
entry point.

Do not report successful execution when the selected
handler has not been implemented.

Successful command execution requires successful
completion of the selected handler without observed
cancellation.

A successful command status must not replace the
independently collected acceptance evidence.

### Command Runner Qualification

Qualify command composition independently of native
runtime resources.

Use deterministic injected dependencies to observe
profile loading, role selection, handler invocation,
cancellation, output, and failure classification.

Verify that help and invalid invocations do not
acquire runtime dependencies.

Verify that invalid or inconsistent profiles do not
reach execution handlers.

Verify that each valid execution request invokes
exactly its corresponding handler.

Qualify executable exit status and output routing
through process-level integration tests.

Cross-build qualification does not replace native
Windows and Hyper-V runtime acceptance.

### Native Host Orchestration Architecture

```mermaid
flowchart TD
    CLI["Executable Composition Root"] --> HOST["Host Acceptance Orchestrator"]

    HOST --> PROFILE["Validated Host Profile"]
    HOST --> CONFIG["Production Configuration"]
    HOST --> STATE["Shutdown State Machine"]
    HOST --> RECEIPT["Receipt and Run Identity Contract"]

    HOST --> PROCESS["Owned Connector Process"]
    PROCESS --> PRODUCTION["Production Host"]

    PRODUCTION --> CONFIG

    HOST --> EVIDENCE["Independent Acceptance Evidence"]
```

The native host acceptance implementation is owned by
a focused `internal/acceptance/host` package.

The executable composition root supplies the host
execution handler.

Keep host orchestration details outside the command
runner.

Reuse existing qualified production configuration and
acceptance components through their established
contracts.

Production components must not depend on host
acceptance orchestration.

Keep the production connector independently
executable.

Do not embed or copy the production command
implementation into acceptance tooling.

### Production Configuration Reuse

```mermaid
flowchart TD
    INPUT["Production Configuration File"] --> LOAD["config.LoadCompiled"]
    LOAD --> COMPILED["CompiledConfig"]

    COMPILED --> ASSIGNMENTS["Policy Assignments"]
    COMPILED --> TELEMETRY["Telemetry Settings"]
    COMPILED --> RESOURCES["Resource Settings"]

    COMPILED --> PRODUCTION["Production Host"]
    COMPILED --> PREFLIGHT["Acceptance Preflight"]
```

Use `config.LoadCompiled` to validate the complete
production connector configuration during host
acceptance preflight.

Do not implement an alternative production YAML
schema, network policy compiler, telemetry settings
compiler, or resource settings compiler.

Use the compiled operational settings to evaluate
acceptance-specific prerequisites where required.

Do not substitute compiled configuration values for
independently observed runtime evidence.

The production connector must run with the intended
production configuration.

Preserve the association between preflight validation
and the configuration supplied to the connector.

Configuration changes must not silently invalidate
previously established integrity or qualification
claims.

### Host Execution Lifecycle

```mermaid
flowchart TD
    START["Validated Host Profile"] --> PREFLIGHT["Read-only Preflight"]

    PREFLIGHT --> CONFIG["Production Configuration Validation"]
    CONFIG --> ENVIRONMENT["Native Environment Validation"]
    ENVIRONMENT --> FRESHNESS["Evidence Destination Validation"]
    FRESHNESS --> INTEGRITY["Artifact and Build Identity"]

    INTEGRITY --> REGRESSION["Native Regression Execution"]
    REGRESSION --> ACQUIRE["Acquire Connector Process"]

    ACQUIRE --> READINESS["Initial Readiness"]
    READINESS --> RECOVERY["Recovery Qualification"]
    RECOVERY --> SHUTDOWN["Shutdown Coordination"]

    SHUTDOWN --> EXIT["Observe Process Exit"]
    EXIT --> CLEANUP["Verify Resource Cleanup"]
    CLEANUP --> EVIDENCE["Complete Host Evidence"]
```

Distinguish read-only preflight verification from
runtime resource acquisition.

Complete all required preflight checks before
starting native regression processes or the
production connector.

Reject unavailable production configuration,
unsupported host environments, invalid artifact
identity, and conflicting evidence destinations.

Do not silently remove, truncate, or overwrite
existing acceptance evidence.

Do not attach to an unrelated connector process or
terminate processes not owned by the acceptance run.

Native regression execution is a separately owned
lifecycle phase.

Require successful native regression results before
starting the production connector.

Preserve the existing standard and capacity
qualification requirements.

### Host Preflight Composition

```mermaid
flowchart TD
    PROFILE["Validated Host Profile"] --> PREFLIGHT["Host Preflight"]

    PREFLIGHT --> CONFIG["Production Configuration"]
    CONFIG --> TELEMETRY["Telemetry Prerequisites"]
    TELEMETRY --> ENVIRONMENT["Native Environment Validation"]
    ENVIRONMENT --> EVIDENCE["Evidence Destination Validation"]

    EVIDENCE --> RESULT["Typed Host Preflight Result"]
    RESULT --> ARTIFACTS["Subsequent Artifact Qualification"]

    CONFIG -->|Failure| REJECT["Rejected"]
    TELEMETRY -->|Failure| REJECT
    ENVIRONMENT -->|Failure| REJECT
    EVIDENCE -->|Failure| REJECT
```

The native host preflight composes qualified acceptance
components within the `internal/acceptance/host` package.

Load and compile the production configuration using the
existing production configuration implementation.

Require authorized virtual machine assignments and the
operational telemetry prerequisites necessary for
acceptance evidence collection.

Validate the native environment before accepting evidence
destinations.

Return the resolved production configuration path, compiled
configuration, connector working directory, and validated
primary evidence destinations as a typed internal result.

Return no partially validated result on failure.

The environment validation dependency is supplied explicitly.

This permits deterministic qualification of host preflight
composition without requiring a Windows or Hyper-V environment
for platform-independent regression tests.

Canonical preflight diagnostics must not expose arbitrary
configuration values, filesystem paths, or underlying
operating system error messages.

### Host Telemetry Prerequisites

Both standard and capacity acceptance require the primary
console and managed file logging outputs to be enabled.

Both logging outputs must permit INFO-level events.

Require local metric output, periodic metric collection,
and shutdown metric collection.

These are acceptance-specific prerequisites evaluated using
the already compiled production telemetry settings.

Do not change or replace the production telemetry
configuration during acceptance preflight.

The configured metric interval must also be compatible
with subsequent runtime observation deadlines.

Runtime qualification must establish that the expected
events and metric snapshots were actually produced.

### Native Environment Observation

```mermaid
flowchart TD
    PLATFORM["Executable Platform Validation"] --> OBSERVE["Native Observation"]
    OBSERVE --> CPU["AMD64 CPUID Observation"]
    OBSERVE --> SCM["Windows Service Control Manager"]

    CPU --> PRESENT["Hypervisor Present Bit"]
    SCM --> VMMS["VMMS Service State"]

    PRESENT --> RESULT["Environment Observation"]
    VMMS --> RESULT

    RESULT --> VALIDATE["Environment Prerequisites"]
```

The native host environment implementation currently
supports Windows AMD64 acceptance executables.

Reject unsupported executable platforms before invoking
native host environment observation.

The AMD64 hypervisor observation reads CPUID leaf one
and evaluates the hypervisor-present feature bit.

A positive CPU observation does not independently prove
the identity of the hypervisor, native host architecture,
root partition capabilities, or Hyper-V socket availability.

Observe the local Hyper-V Virtual Machine Management
Service through native Windows service query operations.

Use the existing pinned Windows system dependency.

Request only service control manager connection access
and service status query access.

Require the management service to be in the running state.

Do not start, stop, reconfigure, or otherwise modify
managed services during preflight.

Track ownership of successfully acquired observation handles.

Attempt handle release in reverse acquisition order.

Observation failures and cleanup failures prevent successful
environment qualification.

Native environment observation must not depend on PowerShell,
external command execution, or CGO.

### Evidence Destination Composition

```mermaid
flowchart TD
    PROFILE["Validated Evidence Filenames"] --> PATHS["Absolute Evidence Paths"]
    SETTINGS["Production Logging Settings"] --> ASSOCIATION["Path Association"]

    PATHS --> ASSOCIATION
    ASSOCIATION --> COLLISION["Collision Detection"]
    COLLISION --> FRESHNESS["Freshness Validation"]

    PATHS --> SHARED["Shared Host Path Primitives"]
    COLLISION --> SHARED
    FRESHNESS --> SHARED

    FRESHNESS --> RESULT["Validated Evidence Destinations"]
```

Resolve the primary console and managed file evidence
destinations within the intended connector working directory.

Verify that the production managed logging path resolves
to the expected managed evidence destination.

Do not modify the global process working directory to
establish this association.

Reject invalid or ambiguous managed logging paths.

Compare evidence destination parent directory identities
and conservatively compare filenames without case sensitivity.

Reject existing evidence destination entries, including
symbolic links whose targets do not exist.

Do not create, truncate, remove, or otherwise modify evidence
destinations during validation.

Reuse shared internal host path primitives for structural
path checks and evidence parent directory observation.

Preserve profile-specific filename validation within the
acceptance profile implementation.

Lexical path association and observed directory identity
do not establish complete filesystem alias equivalence.

Successful preflight validation does not reserve a path
or guarantee that the filesystem remains unchanged.

Subsequent resource acquisition must enforce destination
ownership and protect previously verified inputs.

### Host Preflight Qualification Boundaries

Component qualification uses deterministic injected
environment and operating system dependencies where possible.

Native AMD64 CPU observation is exercised independently
of Windows runtime availability.

Windows-specific environment and management service code
is qualified by cross-build and static analysis before
native execution.

Windows-specific regression tests must also execute in
the intended Windows qualification environment.

A cross-build, a synthetic observation, or a skipped
native smoke test does not constitute successful Hyper-V
runtime acceptance.

The implemented host preflight composition does not yet
authorize connector execution.

Artifact integrity, source identity, configuration identity
binding, mode-specific runtime prerequisites, and exclusive
resource ownership remain subsequent qualification contracts.

### Artifact Integrity and Source Identity

```mermaid
flowchart TD
    PROFILE["Validated Host Profile"] --> EXPECTED["Expected Source Revision"]
    DIRECTORY["Artifact Directory"] --> MANIFEST["Checksum Manifest"]
    DIRECTORY --> BUILD["Build Metadata"]
    DIRECTORY --> BINARY["Executable Artifacts"]

    MANIFEST --> INTEGRITY["Artifact Integrity Verification"]
    BUILD --> IDENTITY["Source Identity Verification"]
    BINARY --> METADATA["Executable Metadata Verification"]

    EXPECTED --> IDENTITY

    INTEGRITY --> RESULT["Verified Artifact Set"]
    IDENTITY --> RESULT
    METADATA --> RESULT
```

Preserve the existing acceptance requirements for
artifact checksums and expected source revision.

Require the artifact set appropriate to the native
acceptance package.

Reject missing required artifacts, invalid manifest
entries, duplicate filenames, and checksum
mismatches.

Require clean committed build source and matching
source revision.

Verify relevant executable build metadata independently
of declared text metadata.

Do not interpret a checksum manifest or embedded
build metadata as a cryptographic signature or proof
of publisher authenticity.

Treat the artifact directory and expected revision
as operator-controlled qualification inputs.

Do not silently continue after observed changes to
verified artifacts.

Preserve legacy acceptance package compatibility
during the migration.

Extend the native artifact packaging contract
separately before switching to native runtime
qualification.

### Native Artifact Verification Contract

```mermaid
flowchart TD
    PROFILE["Validated Host Profile"] --> VERIFY["Artifact Verification"]
    PACKAGE["Artifact Directory"] --> MANIFEST["Checksum Manifest"]
    PACKAGE --> METADATA["Declared Build Metadata"]
    PACKAGE --> BINARY["Executable Artifacts"]

    MANIFEST --> INTEGRITY["SHA-256 Integrity"]
    METADATA --> SOURCE["Declared Source Identity"]
    BINARY --> EMBEDDED["Embedded Build Identity"]

    VERIFY --> INTEGRITY
    VERIFY --> SOURCE
    VERIFY --> EMBEDDED

    INTEGRITY --> RESULT["Verified Artifact Set"]
    SOURCE --> RESULT
    EMBEDDED --> RESULT
```

Keep native host artifact verification independent
of process execution and runtime resource acquisition.

Complete artifact verification before starting native
regression processes or the production connector.

Use the Go standard library for checksum calculation,
embedded Go build metadata inspection, and executable
format inspection.

Do not invoke external checksum utilities, Git,
PowerShell, or the Go toolchain during native artifact
verification.

#### Checksum Manifest Contract

Preserve the existing SHA256SUMS manifest format.

Accept hexadecimal SHA-256 digests followed by
the conventional text or binary checksum separator
and a safe local artifact filename.

Require nonempty manifests and bounded manifest
size, entry count, and entry length.

Reject malformed digests, malformed separators,
duplicate filenames, and unsafe local filenames.

Reject path traversal, directory components,
absolute paths, control characters, Windows device
names, and ambiguous trailing filename characters.

Use conservative case-insensitive duplicate detection
independently of the current verification platform.

Reject entries referring to the checksum manifest itself.

Require all artifacts needed by the selected native
acceptance role.

Verify every listed artifact, including listed artifacts
not directly executed by that role.

Additional unlisted operator configuration files
and runtime evidence destinations are not covered
by the checksum manifest.

Do not treat unlisted files as verified package
artifacts.

#### Artifact Integrity Verification

```mermaid
flowchart TD
    ENTRY["Validated Manifest Entry"] --> OPEN["Read Artifact"]
    OPEN --> REGULAR["Verify Regular File"]
    REGULAR --> HASH["Stream SHA-256"]
    HASH --> COMPARE["Compare Expected Digest"]

    COMPARE -->|Match| VERIFIED["Verified Artifact"]
    COMPARE -->|Mismatch| FAILURE["Verification Failure"]
    OPEN -->|Unavailable| FAILURE
    REGULAR -->|Invalid File Type| FAILURE
    HASH -->|Read Failure| FAILURE
```

Hash artifact contents incrementally without loading
complete executable files into memory.

Reject missing files, directories, symbolic links,
unsupported file types, and unsuccessful reads.

Do not follow artifact filename aliases outside the
intended artifact directory.

Do not acquire write access to verified artifacts.

Do not return a partially verified artifact set
after a verification failure.

Preserve artifact identity for subsequent execution
preconditions.

Successful verification does not reserve filesystem
resources or prevent subsequent file modification.

Revalidate relevant artifact identities before
execution and reject observed modifications.

#### Declared Source Identity

Preserve the existing build-info.txt source
identity contract.

Require a complete expected Git commit revision.

Require exactly one declared source revision,
source tree, source state, target, and CGO setting.

Reject duplicate or inconsistent declarations.

Require a clean committed build source state and
matching expected source revision.

Require the declared target and CGO setting
appropriate to the native acceptance artifact set.

Bound build metadata input size.

Treat branch names, timestamps, module graph
descriptions, and printed binary metadata as
descriptive build information.

Do not substitute printed binary metadata for
independently inspected executable metadata.

A declared Git tree identity does not independently
prove the source tree used to build an executable.

#### Embedded Executable Identity

```mermaid
flowchart TD
    EXECUTABLE["Verified Executable"] --> PE["PE Format Inspection"]
    EXECUTABLE --> GO["Go Build Information"]

    PE --> ARCH["Executable Architecture"]

    GO --> PACKAGE["Module and Package Identity"]
    GO --> TARGET["GOOS / GOARCH / CGO"]
    GO --> VCS["VCS Revision and Modification State"]
    GO --> VERSION["Go Toolchain Identity"]

    ARCH --> RESULT["Validated Build Identity"]
    PACKAGE --> RESULT
    TARGET --> RESULT
    VCS --> RESULT
    VERSION --> RESULT
```

Inspect actual executable format and embedded Go
build information without executing the artifact.

Require the expected Windows AMD64 executable
format independently of declared build settings.

Require the expected project module and package
identity for each executable artifact.

Require consistent Go toolchain identity, target
platform, executable build mode, and CGO settings.

Require path-trimmed builds for native acceptance
executables.

Require Git VCS metadata, the expected source
revision, and an unmodified build source state.

Use explicit VCS stamping when building native
acceptance executables and native regression
test executables.

The artifact inventory demonstrated that the
default Go test build does not provide equivalent
VCS metadata, while explicit VCS stamping provides
revision and modification metadata for the host
regression executable.

Qualify explicit VCS stamping independently for
each required packaged executable.

Embedded package identity alone does not distinguish
all production and regression executable roles.

Preserve the independently qualified artifact
packaging and regression execution contracts.

#### Native Host Artifact Requirements

Require the production host executable, the native
acceptance executable, the host regression executable,
the gateway regression executable, the dependency
diagnostic regression executable, and build metadata.

Require the checksum manifest to cover each of
these artifacts.

Preserve existing legacy acceptance artifacts
during the migration.

Do not modify the legacy package layout as part
of the native verification implementation.

Extend and qualify artifact packaging separately
before switching to native runtime acceptance.

#### Artifact Verification Trust Boundary

Treat the expected source revision, artifact directory,
and acceptance profile as operator-controlled inputs.

Checksum verification establishes consistency with
the supplied checksum manifest.

Embedded build information establishes consistency
with the supplied expected build identity.

These checks do not establish publisher authenticity,
cryptographic source provenance, or protection against
an adversary capable of replacing an entire artifact set.

Do not describe successful artifact verification
as signature verification.

Keep artifact authenticity and signing outside
the current native host acceptance scope.

### Host Runtime Ownership and Evidence

```mermaid
flowchart TD
    HOST["Host Orchestrator"] --> PROCESS["Owned Connector Process"]
    HOST --> EVIDENCE["Owned Evidence Destinations"]

    PROCESS --> OBSERVATION["Independent Runtime Observation"]
    EVIDENCE --> OBSERVATION

    OBSERVATION --> READINESS["Readiness Qualification"]
    OBSERVATION --> RECOVERY["Recovery Qualification"]
    OBSERVATION --> SHUTDOWN["Shutdown Qualification"]

    SHUTDOWN --> STATE["Qualified Shutdown State Machine"]
    SHUTDOWN --> RECEIPTS["Correlated Receipts"]

    PROCESS --> EXIT["Observed Connector Exit Status"]

    EXIT --> RESULT["Host Acceptance Result"]
    STATE --> RESULT
    RECEIPTS --> RESULT
```

Record ownership of acquired processes and evidence
resources explicitly.

Use bounded waits and cooperative cancellation.

Do not report successful host acceptance before
required process exit, shutdown, cleanup, and
evidence contracts are satisfied.

Retain the independently observed connector process
exit status in structured evidence.

Reuse the qualified shutdown state machine and
receipt correlation implementation.

Establish actual readiness, recovery, capacity, and
shutdown behavior through independent runtime
observations.

Preserve primary execution failures when cleanup
also fails.

Missing required evidence and cleanup failures
prevent successful acceptance.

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

## Qualified native artifact verification

The host artifact verification component is implemented in
`internal/acceptance/artifact`. The public `VerifyHostArtifacts`
operation composes checksum manifest acquisition, complete
artifact integrity verification, declared build identity
validation, and executable verification.

The component is independent of the production connector
runtime. It does not launch executables, configure Hyper-V,
or acquire managed runtime resources.

### Verification lifecycle

The implementation acquires an artifact directory using
`os.OpenRoot` and confines artifact-relative filesystem
operations to that directory.

Checksum manifests are limited to 64 KiB and 512 entries.
Declared build metadata is limited to 1 MiB. Artifact digests
are calculated using streaming SHA-256 operations.

Every manifest entry is verified, including additional artifacts
that are not required executables. The complete required artifact
set must be present using its canonical filenames.

Regular-file inspection, acquisition, file identity comparison,
read operations, final observation, and handle release are
composed through a shared artifact observation lifecycle.
Linux acquisition additionally uses nonblocking read-only
opening to avoid blocking on a substituted FIFO.

Previously verified artifacts are inspected using the same
opened file handle for digest calculation and metadata
inspection. File identity and content consistency are checked
before and after the inspection. No partially verified result
is returned when verification or cleanup fails.

### Verified result and integration boundary

`VerifiedHostArtifacts` exposes the artifact directory, declared
source revision, declared source tree, Go toolchain version,
artifact count, and verified digests.

The result owns no open file or directory handles. It does not
represent an atomic or immutable filesystem snapshot. Relevant
artifacts must be revalidated before subsequent process
execution as part of the host process lifecycle.

SHA-256 manifests and declared or embedded build metadata
establish observed integrity and consistency. They do not
establish cryptographic authenticity or independently prove
the declared Git source tree.

The production host executable and host regression executable
can contain the same embedded Go package path. Their roles
cannot be independently distinguished using that package
identity alone.

### Real executable integration qualification

The complete public verification operation was qualified
against five actual Windows AMD64 executables and seven
checksum manifest entries.

The executables were built using Go 1.26.12 from an isolated
clean checkout of source revision
`d71cdb8aa755ea1ff62c0084a77db399c0c1da0a`.

Explicit `-buildvcs=true` is required for executable builds
and regression executable compilation. Default regression
executable compilation was observed to omit VCS metadata.
An earlier linked-worktree build also omitted the expected
VCS settings; the isolated repository checkout produced
the required metadata.

The integration qualification exercised the actual embedded
Go metadata reader and rejected the following negative controls:

- An additional artifact with an inconsistent checksum.
- A missing required executable.
- An executable without embedded VCS metadata.
- An executable with an unexpected package identity.
- An inconsistent expected source revision.
- An invalid Windows executable with a matching manifest checksum.

The real artifact qualification passed all seven scenarios
with the race detector enabled. Permanent component regressions
also exercise the verification contracts using controlled
filesystem fixtures and synthetic executable metadata.

Real executable inspection was performed on the Linux
development platform. Windows AMD64 cross-compilation and
static analysis qualify build compatibility, but do not
replace native Windows and Hyper-V runtime acceptance.

Artifact packaging changes and orchestration integration
remain separate implementation steps.

## Native host process lifecycle architecture

The native acceptance runner replaces the intermediary
PowerShell launcher and command interpreter with direct
ownership of the connector process.

The production connector command line and runtime behavior
remain unchanged.

### Process ownership

```mermaid
flowchart TD
    HOST["Native Host Orchestrator"] --> VERIFY["Revalidate Launch Prerequisites"]
    VERIFY --> EVIDENCE["Acquire Exclusive Console Evidence"]
    EVIDENCE --> START["Start Owned Connector"]
    START --> PROCESS["Production Connector"]
    START --> OBSERVER["Process Exit Observer"]
    PROCESS --> EVIDENCE
    PROCESS --> OBSERVER
    OBSERVER --> RESULT["Observed Exit Result"]
    RESULT --> CLEANUP["Release Owned Resources"]
```

Use a shared internal acceptance process component for
process acquisition, exit observation, bounded waiting,
and explicit termination.

Keep host-specific command construction, configuration,
artifact verification, evidence policy, and acceptance
decisions in the host orchestration component.

Start the exact qualified executable directly, using
an explicit argument list and working directory.
Do not invoke PowerShell, cmd.exe, or another command
interpreter as an intermediary launcher.

The production connector receives the existing
declarative configuration argument and the authorized
external forwarding test option.

Do not change the acceptance runner's global
working directory.

### Launch prerequisites

Revalidate the selected executable against its previously
verified artifact identity and digest before execution.

Revalidate production configuration and evidence
prerequisites before starting the connector.
Configuration changes must not silently invalidate
previously qualified launch prerequisites.

Use the validated artifact directory as the connector
working directory.

Acquire the console evidence file exclusively.
Never truncate or overwrite existing evidence.

Direct standard output and standard error to the same
owned file handle without intermediary shell redirection
or asynchronous console-copy pipelines.

Preserve acquired evidence on subsequent launch or
execution failure.

These checks reduce observable launch-time inconsistencies
but do not establish an atomic verified filesystem snapshot.

### Exit observation and bounded waiting

```mermaid
stateDiagram-v2
    [*] --> Starting
    Starting --> StartFailed: Acquisition failure
    Starting --> Running: Process acquired
    Running --> Waiting: Observe completion
    Waiting --> Exited: Actual process exit
    Waiting --> Waiting: Bounded wait expires
    Exited --> Released: Resources released
    StartFailed --> [*]
    Released --> [*]
```

A successful process start establishes ownership of
exactly that process.

Ensure that the corresponding command wait operation
is executed exactly once.

Retain the actual observed process exit status,
including unsuccessful termination.

Allow bounded and independently cancellable waiting
without implicitly terminating the process.

A cancelled wait is not evidence that the process
has exited.

Do not identify or reacquire an owned process using
an executable name or an unverified process identifier.

The process component does not decide whether an
observed exit constitutes successful acceptance.

### Windows process control

The existing production connector receives cooperative
shutdown requests through its interrupt signal context.

Use an isolated Windows console process group as the
preferred foundation for targeted cooperative shutdown.
Qualify console availability and process group behavior
on Windows before relying on this mechanism.

A targeted control-break event is the intended
cooperative shutdown mechanism. Never broadcast
shutdown events to unrelated console processes.

Control delivery must remain associated with the
owned process and must not target a stale or reused
process identifier.

Separate cooperative shutdown, bounded exit observation,
and forced termination.

Forced termination is a recovery action, not evidence
of successful controlled shutdown.

Do not terminate unrelated processes or claim
process-tree termination solely from direct child
process termination.

Integrate the qualified receipt protocol and shutdown
state machine in the subsequent shutdown coordination
phase.

### Qualification

Exercise the shared process lifecycle using real local
test subprocesses without requiring a Hyper-V runtime.

Cover successful execution, acquisition failure,
unsuccessful exit, bounded waiting, cancellation,
explicit termination, and resource release.

Qualify host-specific launch composition separately.

Windows process group creation and cooperative control
delivery require additional native Windows execution
qualification. Cross-compilation alone is insufficient.

### Native process lifecycle implementation status

The native acceptance implementation provides a shared process
ownership component in `internal/acceptance/process`.

The component starts explicit executable paths with separate
argument vectors and an explicit working directory. It does not
invoke an intermediate command shell.

A successfully started process has exactly one underlying wait
operation. Concurrent observers receive the retained exit result.
Cancellation of an observation does not terminate the owned process.

Cooperative interruption and forced termination are independent
operations. Neither operation constitutes evidence of successful
acceptance without independent exit observation.

On Windows, owned processes are started in isolated process groups
without detaching from the current console. Cooperative interruption
uses a targeted `CTRL_BREAK_EVENT`. The implementation retains the
original process handle, checks process liveness, verifies current
console membership, and rejects invalid group identifiers. It never
uses a broadcast group identifier.

Console membership observation is bounded to 4096 process identifiers.
Unavailable or oversized observations cause interruption to fail
closed. Successful signal submission does not establish delivery or
successful shutdown.

On Linux, cooperative interruption uses the owned process reference
and `os.Interrupt`.

The native host launch composition additionally:

- Revalidates the selected executable against its previously verified
  artifact digest and file observation.
- Revalidates production configuration content against its preflight
  digest.
- Rechecks managed evidence destinations before process creation.
- Acquires console evidence exclusively without overwriting existing
  evidence.
- Redirects connector output directly to the owned console evidence file.
- Retains console evidence ownership until process exit is observed.
- Preserves acquired evidence when process creation fails.

Artifact and configuration observations do not constitute immutable
filesystem reservations. Execution requires an appropriately controlled
artifact directory and execution environment.

Linux subprocess regressions exercise successful and unsuccessful exit,
cancellable observation, concurrent observers, forced termination,
and actual cooperative interruption.

Windows process creation and interruption implementations are included
in the Windows cross-build and static analysis qualification.
The real Windows console interruption regression requires explicit
activation using `HVC_TEST_NATIVE_CONSOLE=1` in a native Windows
console environment.

Native Windows interruption delivery and production Hyper-V connector
shutdown remain subject to runtime acceptance qualification.

Host readiness, runtime evidence observation, coordinated shutdown
receipts, and final acceptance orchestration are subsequent
implementation stages.

## Native host readiness and recovery

The native host acceptance controller distinguishes listener
availability, connected runtime availability, qualified
connectivity, and qualified recovery.

A successfully started host process does not establish any
of these conditions independently.

### Observation architecture

```mermaid
flowchart TD
    PROCESS["Owned host process"] --> WAIT["Bounded observation"]
    CONSOLE["Live console evidence"] --> SNAPSHOT["Bounded evidence snapshot"]
    SNAPSHOT --> DECODE["Strict JSON record decoding"]
    DECODE --> LIFECYCLE["Lifecycle evaluation"]
    DECODE --> CONNECTIVITY["Connectivity evaluation"]
    LIFECYCLE --> WAIT
    CONNECTIVITY --> WAIT
    WAIT --> READY["Qualified readiness or recovery"]
    WAIT --> FAILURE["Process exit, timeout, cancellation, or invalid evidence"]
```

A reusable internal acceptance evidence component owns live
evidence acquisition and JSON record decoding.

The host acceptance component owns lifecycle and connectivity
criteria. Evidence acquisition must not depend on host-specific
event semantics.

The implementation does not introduce new production
observability dependencies or change production log events.

### Bounded live evidence observation

Live console evidence is observed using read-only snapshots.

The snapshot contract preserves the existing acceptance
reader's 16 MiB evidence limit and complete-line semantics.

- Missing evidence is an incomplete observation.
- Evidence acquisition accepts regular files only.
- Each observation captures the available file length before reading.
- Appended bytes beyond the captured length are not consumed.
- Unexpected truncation or changed file identity is rejected.
- Only newline-terminated records are evaluated.
- An incomplete trailing record is ignored until a subsequent observation.
- Complete records must contain valid UTF-8 JSON objects.
- Empty or malformed complete records are rejected.
- Ambiguous duplicate JSON object keys must not be used as evidence.
- Numeric identity and counter fields must retain integer precision.
- Unknown event types and additional fields remain forward compatible.

Record decoding must avoid retaining an unbounded collection
of decoded records. Snapshot evaluation processes records
within the established evidence size limit.

Observations do not modify evidence, acquire exclusive writer
ownership, or represent immutable filesystem reservations.

### Owned process-aware observation

Readiness and recovery observations are bounded by explicit
deadlines and cancellation.

The process exit notification of the already acquired process
is used directly. Process-name discovery is not required.

A completed process before successful readiness observation
is an acceptance failure, regardless of its exit code.

Process availability is checked before observation and before
accepting a successful result.

Polling preserves the existing 500 ms observation interval.
No detached polling worker or independent process ownership
is introduced.

Observation cancellation does not itself terminate the host.
Cleanup remains the responsibility of the process owner.

### Listener and runtime lifecycle

```mermaid
stateDiagram-v2
    [*] --> Started
    Started --> Waiting: host.waiting
    Waiting --> Connected: vm.connected
    Connected --> RuntimeReady: runtime.started
    RuntimeReady --> InitialQualified: Initial flow evidence
    InitialQualified --> RuntimeStopped: runtime.stopped
    RuntimeStopped --> RuntimeCleaned: runtime.cleanup.completed
    RuntimeCleaned --> Rewaiting: host.waiting
    Rewaiting --> Reconnected: vm.connected
    Reconnected --> RecoveredRuntime: runtime.started
    RecoveredRuntime --> RecoveryQualified: Recovered flow evidence
    RecoveryQualified --> [*]
```

The initial listener readiness observation requires the
production host startup and waiting events.

Connected runtime availability requires correlated
`vm.connected` and `runtime.started` events.

The original and recovered runtime identities remain distinct.
Evidence attributed to the previous runtime cannot establish
recovered connectivity.

The managed recovery scenario requires completion of the
previous runtime lifecycle, renewed listener availability,
and a subsequent runtime connection.

Unexpected additional runtime connections, contradictory
lifecycle evidence, and premature process termination must
not establish successful recovery.

#### Rejected transport admission and renewed listener readiness

The native host may reject transport connections without
terminating its listener or acquiring a runtime.

Recognize the explicit admission sequence independently
during initial connection and transport recovery.

```mermaid
stateDiagram-v2
    [*] --> Waiting
    Waiting --> Rejected: vm.rejected
    Rejected --> Waiting: host.waiting
    Waiting --> Connected: vm.connected
    Connected --> RuntimeReady: runtime.started
```

Require the established host service and instance identity,
a warning-level rejection, and one of the producer-defined
rejection reasons: `unauthorized` or
`invalid_transport_address`.

A rejection does not establish listener readiness,
connection readiness, runtime acquisition, or recovery.

Require a renewed `host.waiting` observation before another
connection can establish an acceptance lifecycle transition.

Reject repeated waiting events without an intervening
qualified rejection. Preserve the expected VM identity and
sequential runtime IDs throughout recovery.

The existing observation deadlines remain unchanged.
The acceptance observer does not alter production VM
authorization or control the host listener admission policy.

### Connectivity qualification

The existing PowerShell acceptance criteria remain the
behavioral reference for native connectivity evaluation.

Initial connectivity requires:

- At least two successful TCP flow completions.
- At least one UDP idle expiration with at least three sent
  and three received datagrams.
- Exactly one policy rejection per transport protocol.
- Correlation with the initial runtime identity.

Recovered connectivity requires:

- A second runtime connection.
- At least two successful TCP flow completions in that runtime.
- At least one completed UDP idle expiration with positive
  sent and received datagram counts.
- No TCP capacity rejection in standard acceptance mode.

Capacity mode preserves its additional exact-count,
admission-retry ordering, saturation, release, and readmission
snapshot requirements. Generic lifecycle readiness cannot
replace these capacity-specific evidence predicates.

The acceptance controller must not report successful
connectivity solely from lifecycle events.

### Observation deadlines

The existing host orchestrator observation budgets are retained.

| Observation | Timeout |
| --- | ---: |
| Initial host startup | 30s |
| Initial connectivity evidence | 300s |
| Fresh capacity baseline | 30s |
| Capacity evidence | 90s |
| Recovered connectivity evidence | 600s |

These host observation deadlines are independent of the
existing guest-managed recovery timeout.

Timeouts and cancellation do not relax any acceptance
criterion or imply successful recovery.

### Qualification strategy

Regression qualification covers:

- Missing, empty, growing, malformed, truncated, and oversized evidence.
- Complete records followed by incomplete records.
- Exact numeric decoding and ambiguous JSON rejection.
- Process termination, cancellation, and observation deadlines.
- Valid and invalid lifecycle transitions.
- Initial and recovered flow evidence correlation.
- Standard and capacity acceptance criteria.

Native Linux regression execution and Windows cross-build
qualification precede final native Windows and Hyper-V
acceptance execution.

The production connector and the qualified process lifecycle
implementation remain unchanged.

### Qualified Native Readiness and Recovery Implementation

The native readiness implementation separates bounded evidence acquisition,
structured record decoding, semantic qualification, and process-aware waiting.

The `internal/acceptance/evidence` package provides reusable evidence
observation independently of host-specific acceptance criteria.

Its implementation:

- Limits individual live snapshots to 16 MiB.
- Observes only complete newline-terminated records.
- Rejects malformed UTF-8, invalid JSON, duplicate object keys,
  excessive nesting, and non-object records.
- Preserves exact unsigned integer values and distinguishes missing
  fields from explicit zero values.
- Provides typed access to nested objects and object arrays.
- Rejects observed file substitution and truncation.
- Permits concurrent append operations without claiming filesystem
  immutability or reserving the observed file.
- Performs bounded observation with process-completion and
  context-cancellation checks before accepting readiness.

The `internal/acceptance/host` package implements correlated host lifecycle,
flow, metric, capacity, and recovery qualification.

Lifecycle qualification binds runtime evidence to the host service instance
and the authorized VM identity. Initial connectivity and recovered
connectivity are evaluated against their respective runtime identities.

The capacity qualification retains the observed initial runtime baseline and
requires that baseline to remain observable in subsequent snapshots.
Saturation requires simultaneous active TCP and UDP flows, matching
capacity-rejection events, and the expected counter increments.

Capacity readmission requires successful TCP completion, UDP expiration,
the expected UDP request increase, and a periodic snapshot confirming TCP
session release with the expected request and rejection counters.

The TCP retry allowance preserves the existing acceptance contract:
one initial saturation rejection and at most seven preliminary
readmission rejections before successful readmission.

Recovery qualification requires same-runtime active TCP and UDP evidence
after readmission, cancellation evidence for both protocols, completed
runtime cleanup, and successful connectivity through the recovered runtime.
The previous-runtime active observation must precede the first
cancellation by no more than fifteen seconds.

Live metric freshness requires an observation age between zero and
fifteen seconds. Historical saturation evidence remains usable for
subsequent qualification, but cannot independently establish live readiness.

Missing capacity counter points retain their existing zero-value
interpretation. Malformed or ambiguous matching metric points are rejected.
Counters remain within the non-negative signed 64-bit range.

The process-bound host readiness observer uses the existing owned-process
completion channel and console evidence path. It delegates bounded
observation to the shared evidence package rather than introducing
another polling implementation.

| Readiness operation | Maximum duration |
| --- | ---: |
| Host listener readiness | 30s |
| Initial connectivity | 300s |
| Initial capacity baseline | 30s |
| Live capacity saturation | 90s |
| Recovered connectivity | 600s |

Parent context deadlines and cancellation remain effective throughout
these operations. Process exit is a readiness failure, including when
the process exits successfully. Historical readiness cannot substitute
for the required current runtime state.

Process termination, cleanup, operator coordination, and final evidence
verification remain separate responsibilities.

The module is qualified through focused positive and negative regressions,
real subprocess observation, race-enabled tests, native static analysis,
and Windows cross-compilation and static analysis. These development
checks do not replace execution on a real Windows and Hyper-V host.

## Native final runtime evidence verification

Final runtime evidence verification complements live readiness qualification.
Live observations establish whether the next acceptance operation may proceed.
Final verification establishes whether the completed execution satisfies the
required host, runtime, flow, shutdown, and logging evidence contracts.

### Component responsibilities

The shared `internal/acceptance/evidence` package owns bounded evidence
acquisition, strict JSON decoding, typed field access, and deterministic
record representation.

A dedicated `internal/acceptance/hostevidence` package owns semantic
verification of completed host evidence. It must remain independent of
Windows process acquisition, operator interaction, and Hyper-V APIs.

Both native host acceptance and offline verification consume the same
final evidence verification implementation.

The existing live readiness evaluators remain independent because
historical lifecycle success does not establish current readiness,
and a completed shutdown is not a valid live readiness state.

### Final evidence acquisition

Final evidence acquisition must use the existing bounded observation
and structured decoding foundations rather than introducing a second
JSON parsing implementation.

Unlike live snapshots, final evidence must:

- Exist and contain at least one complete record.
- Consist of regular files without symbolic link substitution.
- Remain within the 16 MiB per-file evidence limit.
- End on a complete record boundary without discarded trailing data.
- Remain consistent in observed file identity, size, and modification time
  throughout acquisition.

Native host acceptance acquires final evidence after the owned process has
exited and its output resources have been released.

Offline verification does not assume ownership of the supplied files.
File observations do not constitute an immutable filesystem reservation
or cryptographic proof of authenticity.

### Structured record identity

Every final evidence record must provide a non-empty event name, the
expected service identity, a supported logging level, and the same
32-character lowercase hexadecimal service instance identity.

Runtime-scoped events must contain both VM and runtime identities.
VM references use the existing lowercase hexadecimal representation,
and runtime identities must be positive exact integers.

Host-scoped events must not carry runtime identity fields.

All runtime-scoped records must refer to the same authorized VM and
one of the observed runtime instances.

Independent logging failure diagnostics invalidate successful acceptance,
even when the managed logger identity is unavailable.

### Complete host and runtime lifecycle

Final lifecycle verification requires the declarative host configuration,
one authorized VM, and the required external TCP and UDP test forwarding.

The controlled native acceptance run requires the initial runtime and
one recovered runtime, with sequential runtime identities and completed
cleanup before replacement.

The initial runtime must demonstrate transport interruption. The final
runtime must terminate after the host shutdown request.

The host shutdown request, completed runtime cleanup, and final host stop
must appear in the required order. The host stop is the final record.

The runtime evaluator verifies gateway initialization, native host DNS
configuration, transport establishment, and the complete lifecycle of
the required DHCP, DNS, HTTP, and UDP services.

Runtime shutdown verification preserves the required ordered shutdown
steps, non-negative durations, zero remaining active handlers, and the
unique final shutdown metric snapshot after all shutdown steps complete.

### Failure and transport diagnostic correlation

Explicit host, runtime, service, telemetry, metric worker, metric
collection, and logging failure events invalidate final acceptance.

An error-level record is not accepted merely because its text resembles
an expected transport interruption.

The existing narrow dependency diagnostic exception is preserved.
The diagnostic must identify the expected dependency and transport
category, report no suppressed events, and correlate to exactly one
eligible interrupted transport-end event within one second.

Correlation uses the same service instance and the latest established
runtime at the diagnostic position. A previous runtime cannot qualify a
diagnostic emitted after a replacement runtime is established.

Transport closure attributed to host shutdown additionally requires
a preceding host shutdown request.

### Final flow and metric evidence

Each runtime must demonstrate successful TCP flows and bidirectional
UDP transfer through the authorized external test forwarding mode.

Final flow verification reconciles observed events with cumulative
metric sums. Counter comparisons must use exact, bounded integer
arithmetic without overflow or floating-point coercion.

The initial runtime requires TCP and UDP policy rejection evidence and
UDP idle expiration with the required datagram counts.

The final runtime requires active UDP evidence before the host shutdown
boundary and subsequent UDP cancellation with matching completion metrics.

All runtimes must finish with zero active TCP and UDP flows.

Final metric verification requires the expected snapshot schema and
service identity, at most 128 metric points, and unique matching sums
with their required dimensions, temporality, and monotonicity.

Unlike capacity baseline observation, required final metric points
must be explicitly present. An absent final active-flow counter
cannot be interpreted as evidence of zero remaining active flows.

Mode-specific capacity and readmission criteria remain mandatory in
addition to final runtime verification.

### Console and file evidence equivalence

Both logging sinks must independently satisfy final evidence verification.

Critical non-debug host, VM, runtime, network, service, DNS, flow, and metric
records, together with error-level dependency diagnostics, are compared
between the console and file sinks.

Comparison excludes only the top-level record timestamp and is independent
of JSON object property ordering. Nested fields, exact numeric values,
event multiplicity, and all other record content remain significant.

Deterministic bounded signatures support content comparison without
retaining additional copies of arbitrary diagnostic messages.

Logging sink equivalence does not replace independent lifecycle
verification in each sink.

### Qualification and ownership boundaries

The completed host evidence verifier must not start or terminate
processes, modify evidence files, or emit successful acceptance receipts.

Process exit evidence, receipt correlation, acceptance report generation,
and operator coordination remain separate integration responsibilities.

Development qualification includes strict positive and negative
regressions, malformed and incomplete evidence, lifecycle ordering,
transport diagnostic correlation, metric reconciliation, sink equivalence,
and Windows build compatibility.

Native Windows and Hyper-V execution remains a separate acceptance gate.

### Native final runtime evidence implementation

The final runtime evidence implementation separates reusable evidence
observation from host-specific acceptance semantics.

The evidence package provides bounded final snapshot acquisition,
strict structured record decoding, exact unsigned integer access,
field presence and cardinality inspection, structured object arrays,
deterministic record digests, and observed source identity comparison.

Final snapshots require non-empty, complete newline-terminated evidence
within the sixteen-mebibyte observation limit. File acquisition checks
the observed regular file identity, size, and modification time before
accepting the completed observation.

The snapshot digest represents the exact observed bytes, including
original line endings. Observed file identities distinguish independent
files from aliases of the same underlying file, including hardlinks.

The host evidence package independently verifies the following
properties for each completed logging sink:

- Consistent host process instance and authorized VM identities.
- Exactly two sequential runtime lifecycles with completed recovery.
- Required runtime service initialization and ordered shutdown.
- Valid transport termination and narrowly correlated dependency errors.
- Successful TCP connectivity in both runtime lifecycles.
- Bidirectional UDP transfer evidence and initial policy rejection.
- Initial UDP idle expiration and controlled final UDP cancellation.
- Cumulative metric reconciliation and zero remaining active flows.

Final metric snapshots require schema version one, the expected service
identity, and no more than 128 structured metric points.

Required sums must be unique and match the expected protocol, dimension,
aggregation type, cumulative temporality, and monotonicity contract.
Optional sums distinguish missing observations from explicit zero values.
Malformed or ambiguous matching observations are rejected.

Metric values retain their exact unsigned integer representation.
Observed UDP transfer totals are accumulated with overflow checks.
Final cumulative counters must account for at least the qualifying
recorded transfer and completion observations.

Critical logging sink equivalence compares deterministic SHA-256
record signatures and their multiplicities. Only top-level timestamps
are excluded from the signatures. Nested object keys are serialized
deterministically, while array order and JSON number representations
remain significant.

The comparison excludes DEBUG records and unrelated informational
records from the critical event set. All records remain subject to
structured decoding and host identity validation.

The public `hostevidence.VerifyHostEvidence` operation independently
qualifies both final logging sinks before checking their equivalence.

The resulting `VerifiedHostEvidence` value contains the verified host
instance identity, VM identity, runtime count, and observed SHA-256
digests of both evidence files.

No partially qualified result is returned after a verification failure.
The verified result represents completed observations rather than
reserved files or continuously maintained filesystem invariants.

The implementation does not introduce external dependencies or
duplicate the production connector's logging and metric facilities.

Native process exit qualification, shutdown receipt correlation,
operator coordination, capacity-specific orchestration, and integration
with the native host and offline verification handlers remain separate
responsibilities.

Focused positive and negative regressions, race-enabled qualification,
native static analysis, and Windows cross-compilation establish the
development qualification of the evidence verification implementation.
Execution on an actual Windows and Hyper-V host remains required for
native acceptance qualification.

### Native shutdown coordination architecture

Native shutdown coordination composes the previously qualified
process ownership, live evidence observation, final runtime evidence
verification, and canonical shutdown receipt contracts.

The shutdown coordinator does not introduce another production
transport protocol, network listener, or background host process.

The production connector and the existing acceptance scripts remain
unchanged.

#### Shared shutdown state ownership

The internal acceptance shutdown package owns the role-specific
shutdown state transitions and correlated receipt identities.

State transitions are independent of operating system facilities,
console input, filesystem acquisition, and subprocess execution.

The host coordinator progresses through the following states:

- Await inactive runtime baseline.
- Authorize guest shutdown preparation.
- Await and validate guest readiness.
- Establish correlated active runtime evidence.
- Request cooperative host shutdown.
- Observe successful owned process termination.
- Verify independently observed final runtime evidence.
- Publish the verified host completion receipt.
- Await and validate guest completion.
- Complete final shutdown acceptance.

Invalid transitions, unexpected receipt kinds, correlation failures,
operation failures, cancellation, and expired deadlines invalidate
the current shutdown run.

Completed and failed states are terminal.

State transitions do not themselves establish the correctness of
external observations. The owning coordinator must qualify the
corresponding operation before advancing the state.

Existing receipt parsing, encoding, run identity generation, and
completion correlation remain the authoritative receipt contracts.

#### Inactive runtime baseline

Shutdown preparation requires the previously qualified recovered
runtime belonging to the current host instance and VM.

The coordinator observes an eligible periodic metric snapshot
within a 90-second deadline.

The baseline requires:

- The expected host instance, VM, and recovered runtime identities.
- A metric snapshot no more than 15 seconds old.
- Explicit and unambiguous TCP and UDP metric values.
- Zero active TCP flows.
- Zero active UDP flows.
- At least one previously observed UDP request.
- Request counters that permit the expected subsequent increment.

The observed timestamp, runtime identity, and TCP and UDP request
counters establish the immutable shutdown baseline.

Historical or unrelated runtime evidence cannot establish the
shutdown baseline.

The coordinator generates the canonical shutdown run identity and
publishes the shutdown authorization receipt only after the
inactive baseline has been qualified.

#### Guest readiness and active flow observation

The coordinator awaits the guest readiness receipt within a
300-second deadline while observing the owned host process.

The receipt must satisfy the canonical shutdown receipt contract
and match the current shutdown run identity.

After accepting the readiness receipt, the coordinator records the
observation boundary for subsequent active flow evidence.

Within a 30-second deadline, the coordinator must observe a fresh
periodic metric snapshot belonging to the same recovered runtime.

The snapshot must be strictly newer than both the inactive baseline
and the accepted readiness observation boundary.

The active snapshot requires:

- Exactly one active TCP flow.
- Exactly one active UDP flow.
- Exactly one additional TCP request relative to the baseline.
- Exactly one additional UDP request relative to the baseline.

Missing, malformed, ambiguous, or contradictory metric values cannot
establish active shutdown evidence.

The qualified active observation is retained for final shutdown
evidence correlation.

No successful shutdown transition may be inferred solely from an
operator receipt.

#### Bounded operator receipt acquisition

Operator interaction remains an explicit acceptance boundary.

The native operator input implementation must provide bounded and
cancellable receipt acquisition.

Receipt framing accepts one bounded line with LF or CRLF termination.
The receipt payload remains subject to the existing strict canonical
receipt parser.

Whitespace normalization, receipt rewriting, and acceptance of
unrelated input are not permitted.

Unexpected input, oversized input, end of input, cancellation, and
receipt deadlines produce explicit failures.

Before host termination, receipt acquisition also observes the
owned process completion signal.

A cancelled receipt operation must not leave an abandoned goroutine
blocked indefinitely on an uninterruptible input operation.

Platform-specific console handling remains outside the shared
shutdown state machine and receipt codec.

#### Cooperative process termination

The host coordinator requests cooperative termination only after
the required active shutdown evidence has been established.

The existing process ownership component delivers the interrupt
to the owned subprocess.

On Windows, the established targeted process group interruption
contract applies.

The coordinator awaits actual process termination within a
60-second deadline.

Successful termination requires:

- An observed exit of the originally acquired subprocess.
- A successful process wait operation.
- An observed exit code of zero.
- Closure of the owned console evidence output.

A successful interrupt request does not establish process exit.

Process identifiers must not be used to reacquire an unrelated
process as a replacement for the existing owned process handle.

Forced termination cannot satisfy successful shutdown acceptance.

#### Failure cleanup

A failed shutdown operation permanently invalidates the run.

Cleanup uses an independent bounded context so that cancellation of
the acceptance operation does not prevent resource recovery.

If the owned process remains active, cleanup may request cooperative
termination when an interrupt has not already been requested.

Cleanup permits up to 10 seconds for cooperative process termination.

If the owned process remains active, cleanup may request forced
termination of that owned process and observe its completion within
a further five-second deadline.

Cleanup preserves the original acceptance failure and records any
additional cleanup failures separately.

Generated runtime evidence remains available for diagnosis.

Cleanup must not publish a successful completion receipt or convert
a failed acceptance run into a successful result.

#### Final shutdown probe verification

Final shutdown verification extends the previously qualified
independent host runtime evidence verification.

Both console and file evidence must independently establish the
required final runtime and shutdown probe observations.

Generic runtime evidence verification and shutdown-specific
verification consume the same acquired final snapshots.

The coordinator must not combine successful generic evidence
verification with shutdown observations obtained by subsequently
reopening potentially changed evidence files.

Each final evidence stream must establish:

- The same host instance, VM, and recovered runtime identities.
- A unique periodic metric observation matching the inactive
  shutdown baseline.
- The expected baseline TCP and UDP request counters.
- Exactly one subsequent completed TCP shutdown probe flow.
- Exactly one subsequent completed UDP shutdown probe flow.
- Cancellation of both probe flows following the host shutdown
  request.
- Positive and valid UDP transfer counters.
- UDP received datagram counts not exceeding sent datagram counts.
  Directional byte counts may differ with request and response sizes.
- Zero active TCP and UDP flows in the final shutdown snapshot.
- Exactly one additional TCP and UDP request relative to the
  inactive baseline.

Final observations must remain consistent with the previously
qualified active shutdown evidence and runtime ordering.

The final verification result retains the independently qualified
runtime identities, evidence digests, and correlated shutdown
probe transfer counters.

Capacity-mode acceptance additionally requires its complete
capacity and readmission evidence contract.

Generic runtime shutdown verification alone cannot establish
capacity-mode acceptance.

#### Native process exit evidence

The native host coordinator establishes process exit evidence
directly through the existing owned subprocess abstraction.

An additional external process observer is not required for native
shutdown coordination.

The derived exit evidence destination uses the console evidence
filename with the suffix `.exit.json`.

Its destination must satisfy the host evidence path acceptance
contract before the production host process is launched.

Existing evidence and conflicting destinations must not be replaced.

The exit evidence report preserves the established schema version
one and contains the observed process exit code and SHA-256 digest
of the qualified final console evidence.

Native digest serialization uses canonical lowercase hexadecimal
representation.

Successful report publication requires a complete report and an
exclusive publication operation that prevents replacement of an
existing destination.

Publication must not expose an incomplete report as successfully
published exit evidence.

The console digest originates from the same acquired final snapshot
used for runtime and shutdown probe verification.

An unsuccessful process exit remains an acceptance failure.
Diagnostic information must preserve its actual observed result.

#### Host completion receipt

The host completion receipt is published only after:

- Successful cooperative termination of the owned subprocess.
- Closure of the console evidence output.
- Independent verification of both final runtime evidence streams.
- Correlated shutdown probe verification.
- Successful publication of the native process exit evidence.

The completion receipt contains the current shutdown run identity
and the digest of the qualified final console evidence.

The coordinator retains the verified shutdown result rather than
reacquiring evidence solely to construct the completion receipt.

#### Guest completion and final correlation

The coordinator awaits the guest completion receipt within a
300-second deadline.

The existing canonical receipt completion correlation verifies
receipt kinds, the shared shutdown run identity, the host console
digest, and nondecreasing guest counters.

Guest completion counters are additionally reconciled with the
retained host shutdown probe UDP transfer observations.

Corresponding datagram counts may differ by at most one.

Corresponding byte counts may differ by at most 4096 bytes.

Counter comparisons must avoid signed arithmetic overflow.

Successful receipt correlation does not replace independent
host runtime evidence qualification.

A successful shutdown result is available only after every
required operation and correlation has completed.

#### Qualification boundaries

Shared state transitions, metric observation, shutdown probe
verification, receipt correlation, exit report publication,
operator input, and process cleanup are qualified independently.

Regression coverage includes invalid ordering, replayed receipts,
identity mismatches, missing metrics, stale observations, unexpected
process exit, cancellation, deadline expiration, evidence mutation,
destination collisions, and unsuccessful cleanup.

Platform-independent components must remain executable in the
Linux development environment.

Windows compilation and static analysis establish compatibility
but do not establish native Windows runtime behavior.

Targeted Windows interruption, interruptible console input,
filesystem publication behavior, and complete host and guest
shutdown coordination require subsequent native Windows and
Hyper-V acceptance qualification.

### Native shutdown coordination implementation

Native host shutdown coordination composes the previously qualified
process lifecycle, live readiness, structured evidence verification,
and receipt correlation components.

The implementation separates protocol state, operator communication,
process termination, evidence publication, and host orchestration.

These responsibilities are implemented in reusable internal packages
without introducing new external dependencies or duplicating production
connector lifecycle operations.

#### Shutdown protocol state

The shutdown package owns the host-side shutdown protocol state.

A shutdown state machine is initialized with one validated run identity.
State transitions enforce the required sequence of baseline verification,
guest authorization, guest readiness, active evidence verification,
shutdown request, process exit observation, final evidence verification,
exit evidence publication, and completion receipt correlation.

Invalid transitions and failed operations cannot establish a successful
shutdown outcome. Failed and completed states remain terminal.

The state machine does not perform filesystem operations, communicate
with the operator, or acquire and terminate processes.

External operations are independently qualified before their successful
completion advances the protocol state.

The coordinating caller owns serialized access to the state machine.

#### Process-bound shutdown readiness

The host readiness observer remains bound to the evidence path and
completion signal of one acquired host process.

Shutdown readiness establishes an inactive baseline in the recovered
runtime before authorizing the guest shutdown probe.

Baseline qualification requires a fresh periodic metric snapshot,
zero active TCP and UDP flows, and explicit cumulative request counters.

The baseline observation is retained with its host instance identity,
VM identity, runtime identity, timestamp, and directional protocol
request counters.

Active shutdown evidence must belong to the same recovered runtime
and follow the accepted guest readiness receipt.

The observation requires exactly one additional TCP request and one
additional UDP request, with one active flow for each protocol.

Historical observations, counter rollback, additional unexpected
requests, ambiguous metric timestamps, and inconsistent identities
cannot qualify the required shutdown progression.

The bounded baseline observation is limited to 90 seconds.
The subsequent active evidence observation is limited to 30 seconds.

Qualifying periodic metric observations must not be older than
15 seconds or originate in the future.

#### Final shutdown probe verification

Final shutdown verification extends the independently qualified host
runtime evidence verifier with shutdown-specific observations.

The console and managed file evidence are each acquired once as
completed bounded snapshots.

The generic host lifecycle, diagnostic, flow, and logging sink
verification operations and the shutdown-specific checks operate
on these same acquired snapshots.

The shutdown verifier independently establishes the expected baseline
and active observations in both evidence sinks.

It verifies that the final TCP and UDP probe flows are cancelled
after the runtime shutdown request, with no remaining active flows
and the exact expected cumulative request progression.

The independently observed UDP probe counters must agree between
the two logging sinks.

The verified result retains the generic host evidence identity and
digests together with the qualified shutdown probe counters.

The result does not require subsequent acquisition of either
evidence file.

#### Guest completion counter correlation

The host shutdown evidence result exposes an independent guest
counter correlation operation.

Guest completion counters must be positive and represent the
required balanced guest datagram exchange.

Host and guest observations are compared independently for sent
datagrams, received datagrams, sent bytes, and received bytes.

The permitted absolute differences are one datagram and 4096 bytes
for each respective directional counter.

Counter comparisons avoid signed conversion overflow and unsigned
subtraction underflow.

The host received datagram count must not exceed its sent datagram
count. Directional byte counts remain independently correlated
and are not required to have the same ordering.

Guest counter correlation does not replace receipt kind, run identity,
console digest, or non-decreasing completion counter verification.

#### Native process termination

The host termination component binds cooperative interruption,
process completion observation, forced termination, and waiting
to one acquired process.

The normal shutdown path permits one cooperative interrupt attempt
and requires a successful observed exit with exit code zero.

The controlled process exit observation is bounded to 60 seconds.

An interrupt request alone is not evidence that the process has
terminated successfully.

Failure cleanup uses an independent context so that cancellation of
the acceptance operation does not prevent process cleanup.

Cleanup preserves the single cooperative interrupt attempt and
allows up to ten seconds for graceful process completion.

If the owned process remains active, forced termination is followed
by a bounded completion observation of up to five seconds.

Forced termination is restricted to the owned process and cannot
qualify a successful controlled shutdown.

Completion observation releases the acquired console evidence handle
through the existing host process lifecycle operation.

Cleanup failures remain visible alongside the initiating failure.
Cleanup does not remove previously acquired runtime evidence.

#### Exit evidence publication

The exit evidence package derives the exit report destination from
the configured console evidence path by appending `.exit.json`.

The report contains schema version one, exit code zero, and the
lowercase SHA-256 digest of the independently verified console
evidence snapshot.

Publication requires an observed successful process exit.

The report digest is obtained from the verified evidence value.
Publication does not reopen or rehash the console evidence file.

The destination is validated during host preflight and revalidated
before process acquisition.

Shutdown integration also verifies the destination before starting
the protocol.

The report is written to a private temporary file in the same
directory, synchronized, and closed before publication.

Hard-link publication prevents replacement of an existing destination
and exposes the completed report without exposing a partially written
report at the destination.

Concurrent publication permits only one successful acquisition of
the destination.

This publication operation does not establish directory durability
across a system failure.

A cleanup failure after publication remains an error even if the
completed report has already become visible.

Native Windows filesystem publication behavior remains subject to
runtime qualification on the supported host platform.

#### Bounded operator receipt communication

The operator package implements bounded receipt input and canonical
receipt publication independently of the shutdown state machine.

Input accepts a single complete LF- or CRLF-terminated receipt
within the 256-byte receipt limit.

The reader does not consume subsequent receipt lines or normalize
arbitrary input whitespace.

Output emits a canonical receipt followed by one LF.

Receipt observations require bounded contexts and support monitoring
of the owned process completion signal.

Process completion, cancellation, input failure, malformed receipts,
and publication failure remain distinguishable error conditions.

Native input and output adapters avoid background reader or writer
goroutines that could outlive a cancelled acceptance operation.

The native Linux implementation supports terminals and pipes using
scoped nonblocking descriptor operations.

The original descriptor flags are restored after each operation.
The supplied descriptors remain owned by the caller.

The native Windows input implementation consumes console keyboard
events and handles supported key repetitions.

The console input queue requires an exclusive consumer during the
receipt operation. Concurrent input readers or queue flushing are
outside the supported ownership contract.

Windows input does not implement a general interactive line editor
or automatic receipt echoing.

Redirected Windows input and output streams are not supported by
the native console adapters.

Pending native operations are observed using a 25-millisecond
polling interval.

The Windows native output adapter uses synchronous console writes
for bounded canonical receipt content.

Context and process status are checked before and after the
operation, but a blocked synchronous Windows console call cannot
be guaranteed to return within the context deadline.

Cancellation and publication errors do not imply that previously
written console content has been rolled back.

These console behaviors require actual Windows runtime qualification.

#### Shutdown orchestration

The host shutdown coordinator composes the qualified operations
and owns their ordered progression through the shutdown state machine.

The coordinator publishes authorization only after inactive baseline
qualification and accepts guest readiness before observing the
correlated active probe.

Operator receipt input is bounded to 300 seconds per receipt.
Receipt publication uses a 30-second bounded context.

Pre-exit operator operations are bound to the owned process
completion signal.

After successful exit observation, operator operations no longer
require the terminated process to remain active.

Final runtime evidence is verified once after successful process
completion.

The verified console digest is retained for exit evidence publication
and the host completion receipt.

The subsequent guest completion receipt must satisfy run identity,
digest, and completion counter correlation.

A shutdown result is returned only after all required operations
and protocol transitions succeed.

Failures invalidate the active shutdown state and trigger owned
process cleanup. The returned error retains relevant cleanup failures.

The coordinator does not attempt to roll back previously published
receipts or valid evidence files.

Protocol completion establishes successful shutdown coordination,
not successful completion of the entire acceptance role.

#### Owned host process integration

The owned host shutdown binding connects the coordinator to the
actual acquired host process and its associated evidence destinations.

The live readiness observer and termination operations must reference
the same process completion signal.

The bound console evidence path must match the acquired console
handle, and the required evidence destinations must remain distinct.

Binding validates the required operations without terminating the
process or publishing evidence.

The owning integration operation establishes termination ownership
before constructing the remaining shutdown operations.

Failures during binding or coordinator construction trigger cleanup
through the established termination component.

After coordinator execution begins, the coordinator owns failure
cleanup. The caller must not perform a duplicate termination sequence
after transferring that responsibility.

The integration retains the typed verified shutdown evidence result
rather than reconstructing evidence from paths or receipt content.

#### Qualification and integration boundaries

Development qualification includes preserved RED regressions,
positive and negative protocol transitions, cancellation, timeout,
counter boundaries, concurrent report publication, native operator
descriptor behavior, real subprocess termination, owned process
binding, and repeated race-enabled observations.

Native static analysis and Windows cross-compilation establish
additional platform compatibility evidence.

A successful end-to-end shutdown through the production process
binding remains an integration qualification requirement.

The native host role must still integrate the complete preflight,
artifact validation, process acquisition, initial readiness,
capacity qualification where required, managed recovery, and
shutdown sequence.

Capacity-specific final acceptance requirements remain mandatory
and are not replaced by a successful shutdown result.

Actual Windows console communication, targeted process interruption,
filesystem publication, and Hyper-V runtime behavior must be
qualified on the supported native host platform.

Guest role integration and independent offline verification remain
separate implementation responsibilities.

## Native host handler integration

The native host handler composes the qualified acceptance components
into one complete host acceptance execution.

The integration does not introduce alternative production configuration,
artifact verification, process lifecycle, receipt protocol, or runtime
evidence implementations.

The executable composition root supplies the host handler through the
existing native command runner dependency contract.

The command runner remains responsible for argument handling, profile
loading, role dispatch, and canonical command exit classification.

The host acceptance package remains responsible for orchestration
details and the ownership of host acceptance resources.

### Complete host execution sequence

```mermaid
flowchart TD
    HOST["Native Host Handler"] --> PREFLIGHT["Read-only Preflight"]
    PREFLIGHT --> ARTIFACTS["Artifact Verification"]
    ARTIFACTS --> REGRESSIONS["Native Regression Execution"]
    REGRESSIONS --> REPORT["Regression TAP Evidence"]
    REPORT --> ACQUIRE["Acquire Owned Connector"]

    ACQUIRE --> LISTENER["Listener Readiness"]
    LISTENER --> INITIAL["Initial Connectivity"]
    INITIAL --> MODE{"Acceptance Mode"}

    MODE -->|Standard| RECOVERY["Managed Recovery"]
    MODE -->|Capacity| CAPACITY["Capacity Qualification"]
    CAPACITY --> RECOVERY

    RECOVERY --> SHUTDOWN["Shutdown Coordination"]
    SHUTDOWN --> FINAL["Final Evidence Verification"]
    FINAL --> MODESPECIFIC["Mode-specific Verification"]
    MODESPECIFIC --> RECEIPTS["Completion Receipt Correlation"]
    RECEIPTS --> ACCEPTANCE["Final Acceptance Report"]
```

Validate the acceptance mode and required integration dependencies
before acquiring runtime resources.

Resolve the configured artifact directory once and retain the resolved
directory throughout subsequent qualification and process acquisition.

Do not modify the declared production configuration or silently change
the supplied acceptance mode.

Complete all required read-only preflight and artifact identity
operations before launching native regression executables.

The required regression and final acceptance report destinations
must be validated before process acquisition.

Existing evidence or report destinations must not be overwritten.

The host handler must not establish successful completion by returning
a partially qualified result.

### Native regression execution

Native regression execution is a required independent phase for both
standard and capacity acceptance modes.

Execute the following previously verified test executables:

| Executable | Go test timeout |
| --- | --- |
| `hyperv-connect-host.test.exe` | 120 seconds |
| `hyperv-connect-gateway.test.exe` | 180 seconds |
| `hyperv-connect-dependencylog.test.exe` | 120 seconds |

Preserve the existing Go test arguments for verbose execution and
one uncached test execution.

Use direct executable invocation with a separate argument vector
and the verified artifact working directory.

Revalidate each executable against its verified artifact identity
immediately before process acquisition.

Execute the test suites sequentially.

Use the qualified process lifecycle component to acquire each
regression process and independently observe its exit status.

The test executable's internal Go test timeout does not replace
an independently bounded acceptance observation deadline.

Cancellation, timeout, unsuccessful exit, unavailable executable,
or incomplete process cleanup prevents regression qualification.

Only successfully acquired processes may be terminated by the
acceptance implementation.

Cleanup uses independent bounded observation when the normal
acceptance context has already been cancelled.

Preserve the regression diagnostic output without treating arbitrary
test output text as independently verified process completion.

Do not require the native host handler to execute the legacy
PowerShell orchestration scripts.

Legacy evidence regression suites remain part of repository
qualification during the migration.

The production connector must not be started unless all three
native regression suites have completed successfully.

### Host acceptance report ownership

Preserve the established machine-readable regression and final
host acceptance TAP evidence contracts.

The regression report and final acceptance report are distinct
acceptance artifacts with separate publication phases.

Use the established `host-regression.tap` and
`host-acceptance.tap` destinations in the artifact directory.

Validate report destination freshness and prevent collisions with
production configuration, runtime evidence, and verified artifacts.

Publication must not overwrite previously generated evidence.

Reuse the qualified no-replacement evidence publication approach
where appropriate rather than introducing a second filesystem
publication mechanism with weaker guarantees.

Regression report success requires the independently verified
environment, artifact identity, and successful native regression
process results.

Final acceptance report success requires the complete runtime
qualification and successful shutdown receipt correlation.

A successful regression report from an earlier phase does not
establish successful final host acceptance.

Failure handling preserves generated evidence and does not fabricate
successful results for incomplete phases.

The native report representation must retain the required existing
qualification semantics, including regression execution, structured
runtime evidence, recovery, logging sink equivalence, and observed host
process exit.

### Runtime orchestration ownership

The host handler owns a successfully acquired connector process until
shutdown coordination ownership has been explicitly transferred.

Any failure before that transfer must trigger cleanup through the
qualified owned-process termination component.

After transfer, the shutdown coordinator owns its failure cleanup.

The outer handler must not repeat termination or release operations
owned by the shutdown coordinator.

An observed unsuccessful process exit, incomplete observation, or
cleanup failure cannot qualify successful acceptance.

The handler must preserve the primary failure and relevant
independent cleanup failures.

The connector process must remain associated with the verified
artifact directory, production configuration, and acquired console
evidence resources.

### Operator phase coordination

The native host handler provides the operator with the information
necessary to start and coordinate the guest acceptance procedure.

The instruction to start guest acceptance is published only after
the listener readiness observation succeeds.

Human-readable phase instructions remain distinct from canonical
machine-readable shutdown receipts.

Operator communication must not expose arbitrary production
configuration content or unvalidated underlying error messages.

Reuse the qualified native operator receipt adapters and shared
run identity contract.

Generate one shutdown run identity for each host acceptance run.

The shutdown coordinator retains ownership of authorization,
readiness receipt observation, shutdown initiation, host completion
publication, and guest completion correlation.

Do not publish a successful overall acceptance status merely because
an individual readiness or shutdown receipt operation succeeded.

Console input and output retain their documented exclusive ownership
and native platform restrictions.

### Mode-specific runtime qualification

Standard acceptance requires the existing initial connectivity,
policy rejection, idle expiration, managed recovery, recovered
connectivity, and coordinated shutdown evidence.

Capacity acceptance requires all standard acceptance properties
together with the complete capacity qualification sequence.

Capacity mode additionally qualifies the initial inactive TCP
and active UDP baseline, simultaneous saturation, bounded admission
retries, TCP session release, UDP idle expiration, readmission,
and the active flow cancellation evidence required for recovery.

Retain the originally observed capacity baseline as a typed
acceptance value throughout subsequent execution.

Do not reacquire or redefine the baseline after capacity
qualification has started.

Live saturation readiness requires a fresh observation.

Final capacity verification must instead evaluate the historical
sequence and its ordering relative to the retained baseline.

Do not require an initial runtime metric timestamp to remain fresh
relative to the wall clock after managed recovery and final shutdown.

### Final capacity evidence composition

The existing live capacity evaluator includes active runtime
and live observation requirements.

A completed host evidence stream must not be rejected merely
because its runtime has already stopped successfully.

Reuse the existing capacity observation decoding and progression
predicates for final capacity verification.

Keep live process observation and final evidence verification
as distinct composition operations.

The final capacity verifier requires the original baseline
identity, baseline timestamp, and baseline counter values.

It qualifies the complete initial-runtime capacity progression
and the required recovery cancellation observations.

Generic final runtime lifecycle and flow reconciliation remain
independently required.

Capacity-specific final qualification must be performed separately
against both completed logging sinks.

The final shutdown evidence composition must provide these
mode-specific checks with the same acquired snapshots used for
generic lifecycle and shutdown evidence verification.

Do not acquire new final evidence snapshots solely to repeat
capacity verification.

The existing generic and standard shutdown evidence entry points
remain available without requiring capacity-specific knowledge.

Introduce additional final verification composition through a
focused explicit integration contract.

A capacity verification failure prevents host completion receipt
publication and successful final acceptance.

The mode-specific verification operation cannot modify evidence,
terminate processes, or publish acceptance success.

### Acceptance completion

Overall host acceptance requires successful completion of all
applicable phases:

- Native environment and configuration preflight.
- Verified artifact identity and build metadata.
- Successful native regression execution.
- Initial listener and connectivity readiness.
- Capacity qualification when required by the acceptance mode.
- Managed recovery and recovered connectivity.
- Cooperative process shutdown and successful observed exit.
- Independent final runtime evidence verification.
- Mode-specific final evidence qualification.
- Correlated guest completion receipt.
- Required acceptance evidence publication.

The final acceptance report and returned successful command result
must follow these qualification operations.

A valid host completion receipt is not by itself evidence that
the guest completion receipt has been accepted or that the
overall host acceptance role has completed.

### Composition root and cancellation

Bind the native host handler in the existing command dependency
composition root.

Do not move host orchestration logic into argument parsing,
profile loading, or command dispatch.

Keep guest and offline verification handlers independently owned
and unavailable until their respective integration milestones
are explicitly implemented.

The executable entry point must support cooperative cancellation
of an active host acceptance execution.

Parent cancellation must reach readiness observation, regression
observation, and operator communication where supported.

Cancellation must not disable independent owned-process cleanup.

An unsuccessful or cancelled acceptance operation cannot return
the successful native command exit classification.

### Integration qualification boundaries

Qualify the integration through deterministic operation
composition regressions and independently owned process tests.

Verify successful standard and capacity execution sequences,
failure at each required phase, cancellation, deadline expiration,
report publication conflicts, and cleanup ownership transfer.

Verify that missing or failed native regression execution prevents
production connector acquisition.

Verify that failed capacity-specific final evidence qualification
prevents successful host completion publication.

Previously qualified component regressions remain protected.

Development qualification includes race-enabled regressions,
native static analysis, and Windows build compatibility.

Artifact packaging, native Windows console behavior, native
regression execution, and actual Hyper-V runtime acceptance require
separate qualification before the legacy host orchestration is
replaced operationally.

Concurrent multi-VM acceptance and scaling remain outside the
current single-VM integration scope.

### Native host handler implementation

The native host handler composes the qualified host acceptance
components through `internal/acceptance/host.Run`.

The command entry point binds the validated host role to this
function without duplicating orchestration logic.

The handler executes preflight, artifact verification, run identity
generation, report destination revalidation, native regression
execution, regression report publication, connector acquisition,
runtime qualification, controlled shutdown, and final acceptance
report publication in that order.

The connector is acquired only after successful native regression
qualification and publication of the regression TAP report.

One termination coordinator is retained throughout the acquired
process lifecycle. Runtime orchestration transfers cleanup
responsibility to the shutdown coordinator without reacquiring
the process or replacing its termination coordinator.

Cancellation immediately following connector acquisition does
not bypass runtime ownership or cleanup.

Standard mode applies generic final shutdown verification.
Capacity mode additionally qualifies the retained initial capacity
baseline against both independently acquired final evidence snapshots.

Canonical receipts use standard output. Human-readable instructions,
native regression output, and diagnostics use standard error.

Instruction and receipt publication share bounded native writing
mechanics with separate validation contracts.

Guest execution is announced only after host listener readiness
has been qualified.

Interrupt and termination signals cancel the command execution
context. Failure cleanup retains independent bounded deadlines.

Native exit reports and host TAP reports share exclusive atomic
publication. Existing destinations are never overwritten.

A successfully published regression report is preserved following
subsequent runtime or shutdown failure.

Final acceptance report publication requires successful shutdown
completion, including guest receipt and transfer counter correlation.

Focused regression development, race-enabled qualification, native
static analysis, Windows cross-compilation, and Linux executable
dispatch tests establish development qualification of the handler.

Native synchronous console calls retain the documented operating
system limitations.

The production connector and the legacy acceptance tooling remain
unchanged.

At this host qualification milestone, guest orchestration,
offline verification, acceptance package integration, and actual
Windows and Hyper-V qualification remained outstanding.

## Native guest handler architecture

This section defines the implemented native guest architecture
and its acceptance contracts.

The qualified host and guest handlers share the existing acceptance
components without introducing production connector policy changes.

### Component boundaries

```mermaid
flowchart TD
    CLI["Native CLI"] --> GUEST["Guest Orchestration"]
    GUEST --> NETWORK["Native Network Probes"]
    GUEST --> SERVICE["Managed Service Lifecycle"]
    GUEST --> STATE["Guest Shutdown State"]
    GUEST --> REPORT["Guest Evidence Publication"]
    NETWORK --> TCP["TCP Probes"]
    NETWORK --> UDP["UDP Probes"]
    NETWORK --> DNS["DNS Validation"]
    NETWORK --> HTTP["HTTP Probes"]
    NETWORK --> HELD["Held Flow Ownership"]
    SERVICE --> PROCESS["Qualified Process Management"]
    STATE --> RECEIPT["Qualified Receipt Contract"]
    STATE --> OPERATOR["Qualified Operator IO"]
    REPORT --> PUBLICATION["Atomic Report Publication"]
```

Keep protocol-specific probes in
`internal/acceptance/networkprobe`.

Keep guest lifecycle and acceptance orchestration in
`internal/acceptance/guest`.

Neither package acquires host runtime ownership or modifies
production connector policy.

Reuse validated profiles, bounded process management,
receipt correlation, operator IO, and atomic publication.

Evaluate existing standard library capabilities and the
already pinned DNS library before adding custom protocol
implementation or dependencies.

### Managed guest executable trust

Resolve managed service executables exclusively through the
fixed supported system paths.

Validate root ownership and filesystem permissions for
each traversed directory, symbolic link, and executable.

The exact `/nix/store` directory additionally supports the
root-owned sticky `1775` permission layout observed on
NixOS. This exception does not extend to similarly named
directories, redirected store roots, or store descendants.

Every subsequent component remains subject to independent
ownership and permission validation.

Missing components inside a resolved symbolic link target
and untrusted components remain operational failures.
Neither condition permits executable fallback.

Do not modify Nix store permissions, weaken executable
ownership requirements, or introduce environment-controlled
executable discovery to accommodate NixOS.

### Native probe contracts

| Probe | Required behavior |
| --- | --- |
| TCP admission | Source-bound connection to authorized endpoint |
| TCP rejection | Explicit connection refusal |
| UDP echo | Exact randomized payload response |
| UDP rejection | Explicit connection refusal |
| DNS | Validated request-response correlation |
| HTTP | Expected gateway response without proxy use |
| Capacity | Simultaneous admitted and rejected flow observations |
| Held flows | Explicit socket ownership and bounded release |

Timeouts alone must not establish policy rejection.

Capacity rejection observations remain provisional until
qualified host evidence confirms the corresponding
capacity outcomes.

Preserve declared source addresses and endpoint order.

Do not perform implicit destination discovery, network scans,
proxy fallback, or automatic policy modification.

Use the configured DNS response code for the fixed upstream
query name `example.invalid`.

Independently verify expected IPv4 answers for configured
DNS resolution tests.

Validate DNS transaction identity, response flags, question,
record boundaries, response code, and message completeness.

Preserve UDP datagram boundaries and DNS-over-TCP framing.

Reject malformed responses, unexpected trailing data, invalid
counter transitions, and incomplete exchanges.

Count only completed and validated DNS exchanges.
Prevent signed counter overflow before updating counters.

### Probe timing and resource ownership

Preserve the following existing acceptance timing contracts.

| Operation | Baseline |
| --- | --- |
| Individual socket operation | 5 seconds |
| UDP idle expiration | 60 seconds |
| UDP idle observation grace | 5 seconds |
| Capacity telemetry observation | 12 seconds |
| Held flow lifetime | 600 seconds |
| Shutdown UDP keepalive interval | 15 seconds |
| TCP admission retry budget | 10 seconds |
| Maximum TCP admission attempts | 8 |
| TCP retry initial delay | 100 milliseconds |
| TCP retry maximum delay | 500 milliseconds |

Respect earlier parent context deadlines.

Retry authorized TCP admission only for the documented
connection refusal and slot release conditions.

Do not transparently retry negative policy probes.

Preserve the same UDP socket across the initial idle
expiration observation.

Cancellation must unblock owned socket operations and release
all acquired resources.

Do not release unrelated sockets or processes.

### Guest acceptance sequence

```mermaid
flowchart TD
    PREFLIGHT["Dormant Guest Preflight"] --> START["Start Owned Service"]
    START --> DHCP["Observe DHCP Address and Default Route"]
    DHCP --> READY["Gateway Readiness"]
    READY --> INITIAL["Initial Connectivity and Probes"]
    INITIAL --> MODE{"Capacity Mode"}
    MODE -->|Yes| CAPACITY["Capacity Qualification"]
    CAPACITY --> HOLD["Admit and Hold TCP and UDP"]
    HOLD --> RECOVERY["Managed Transport Recovery"]
    MODE -->|No| RECOVERY
    RECOVERY --> RECHECK["Recovered Connectivity and Probes"]
    RECHECK --> SHUTDOWN["Correlated Host Shutdown"]
    SHUTDOWN --> RELEASE["Release Owned Resources"]
    RELEASE --> STOP["Verify Successful Service Stop"]
    STOP --> COMPLETE["Publish Guest Completion"]
```

Initially require the fixed managed service
`hyperv-connect.service` to be loaded, inactive, dead,
and successful.

Reject pre-existing report destinations.

Create a private report directory and preserve exclusive
ownership of all generated evidence.

Use explicitly authorized, bounded service operations.

Do not permit profile-selected service names or commands.

Validate the identity of the declared persistent interface
during preflight, without requiring carrier, an assigned
IPv4 address, or a default route.

After starting the owned service, observe the exact IPv4
prefix and active default route through the configured
gateway before performing the gateway HTTP readiness check.

Retry incomplete network configuration within the existing
bounded readiness deadline.

The interface and DHCP client remain declaratively managed
by the guest operating system. Acceptance only observes
their state; it does not assign addresses, configure routes,
or invoke another DHCP client.

The address in the acceptance profile is an expected
observed value, not a network configuration instruction.

Observe direct gateway HTTP, gateway DNS over UDP and TCP,
and the configured system resolver independently.

Preserve the distinction between local gateway resolution
and native host DNS resolution.

### Capacity and recovery coordination

Capacity mode establishes simultaneous TCP and UDP admission,
observes additional connection attempts, verifies continued
use of admitted flows, and verifies readmission.

Observe the required UDP idle expiration before reusing
capacity slots.

Coordinate recovery using an explicitly owned held-flow
operation rather than an independent unmanaged subprocess.

Observe gateway connectivity before stopping the service.

Verify transport interruption before releasing recovery hold
sockets and restarting the service.

Require acknowledged socket release before restart.

Independently observed absence of the expected source
address on the valid managed interface establishes
unavailability of the source-bound gateway probe.

The absence of a default route alone does not establish
transport interruption. If the expected source address
remains present, perform the classified HTTP observation.

Preserve operational observation and socket failures.
Do not globally classify source-address acquisition errors
as successful interruption observations.

Require the exact IPv4 prefix, active default route, and
successful gateway HTTP observation during initial recovery
verification and after service restoration.

Preserve the existing attempt and overall recovery deadlines.

Rerun the mandatory guest connectivity and network probes
after successful restoration.

Use bounded cleanup even if recovery, authorization,
or subsequent evidence publication fails.

### Guest shutdown protocol

```mermaid
sequenceDiagram
    participant H as Host
    participant G as Guest
    participant S as Managed Service
    H->>G: HVC1 SHUTDOWN-AUTHORIZED
    G->>G: Admit TCP and UDP and validate DNS
    G->>H: HVC1 SHUTDOWN-READY
    H->>H: Verify active evidence and control shutdown
    G->>G: Independently observe transport loss
    H->>G: HVC1 HOST-STOPPED
    G->>G: Correlate receipt and release owned sockets
    G->>S: Stop owned service
    G->>S: Verify inactive and successful state
    G->>H: HVC1 GUEST-ACCEPTED
```

Guest observation and operator receipt input may overlap.

Require both independent transport loss observation and
the correlated host completion receipt before successful
guest shutdown completion.

Preserve transport observation evidence independently of
the operator receipt.

Reject repeated, mismatched, out-of-order, or malformed
receipts using the qualified canonical codec.

Repeat the host console digest in the guest completion
receipt.

Require positive, balanced, and nondecreasing completed
transfer counters.

Cancellation and failure must release owned resources
without publishing a successful completion receipt.

### Evidence and report compatibility

Preserve the existing guest connectivity and recovery
report filenames and required TAP semantics.

The initial and recovered connectivity reports retain
ten mandatory checks and two documented optional skips.

The recovery report retains the three required checks
and the measured recovery observation.

Preserve phase-specific network evidence and distinguish
guest observations from host-side verification.

Replace legacy synchronization markers only through an
explicitly qualified equivalent native ownership contract.

Publish complete reports atomically without overwriting
existing destinations.

Use standard output for canonical operator receipts and
standard error for human-readable instructions.

Do not expose credentials or unrestricted application
payloads in diagnostics.

### Controlled implementation sequence

1. Native network probe foundations and DNS validation.
2. Authorized and denied TCP and UDP probes.
3. HTTP and guest connectivity observations.
4. Initial and recovered probe execution.
5. External and local service capacity qualification.
6. Held-flow ownership and coordinated release.
7. Guest preflight and managed service lifecycle.
8. Native recovery orchestration.
9. Guest shutdown state and receipt coordination.
10. Guest evidence and TAP report publication.
11. Complete guest handler and native CLI binding.
12. Canonical repository and behavioral qualification.

New behavioral contracts require independently qualified RED
and GREEN regression milestones.

Establish the independent regression before implementing the
behavior. Preserve its identity throughout the GREEN milestone.
A compilation failure alone does not establish a behavioral RED
milestone.

Supplement the original regressions with risk-based boundary
tests covering relevant invalid inputs, timing constraints,
cancellation, resource ownership, cleanup, state transitions,
and evidence integrity.

Supplementary boundary tests may pass immediately when the
existing implementation already satisfies the contract.
Do not introduce artificial failures or duplicate established
regressions solely to increase statement coverage.

A newly discovered behavioral defect requires an independent
reproducing RED regression before its correction.

Boundary tests may reside in dedicated boundary test files
when they represent a coherent extension of an existing
component contract. The filename alone is not a qualification
requirement.

Preserve the existing qualified components and legacy
acceptance regressions throughout development.

Real Windows and Hyper-V acceptance remains a separate
qualification stage.

### Native network probe implementation

The native network probe implementation resides in
`internal/acceptance/networkprobe`.

The package encapsulates protocol validation, source-bound
socket operations, probe-specific resource ownership,
and acceptance phase execution.

It does not depend on profile decoding, operator input,
guest service management, or host process ownership.

#### Protocol and transport qualification

DNS probes validate correlated transaction identities,
response flags, question identities, response codes,
message boundaries, and expected IPv4 answers.

Negative DNS expectations remain distinct from positive
address-resolution expectations.

UDP DNS exchanges account for successful datagram and
byte transfers. Counter accumulation rejects inconsistent
values and integer overflow.

TCP DNS supports complete and split request-response
exchanges using bounded length-prefixed messages.

HTTP gateway probes validate the expected response
without using an HTTP proxy or following redirects.

System resolver probes validate the configured resolver
result independently of direct UDP and TCP DNS exchanges.

Sources and endpoints use typed IPv4 addresses.

Socket operations use bounded contexts and temporary
deadlines. Cancellation unblocks owned operations.
Deadline cleanup failures invalidate the affected probe.

TCP and UDP policy rejection requires an explicit,
unambiguous network refusal. Missing responses alone
cannot establish policy rejection.

A controlled capacity observation may establish a
negative connection attempt through a complete bounded
timeout. Correlated host rejection and metric evidence
remain necessary for complete capacity acceptance.

#### Initial and recovered probe execution

The package exposes `RunInitial` and `RunRecovered`
through a typed `ExternalProbeSettings` configuration.

The initial phase executes:

1. Local UDP echo.
2. First authorized TCP admission.
3. Second authorized TCP admission.
4. TCP policy rejection.
5. UDP policy rejection.
6. Initial UDP DNS lifecycle observation.

The initial UDP DNS lifecycle validates three successful
exchanges, observes the configured idle expiration and
grace interval, and validates one further exchange.

The recovered phase validates both authorized TCP
admissions and one successful UDP DNS exchange.

Capacity mode permits bounded TCP admission retries
only for the second authorized connection.

The complete initial phase returns counters for exactly
four successful DNS exchanges. The recovered phase
returns counters for exactly one successful exchange.

Failed or incomplete phases do not return successful
transfer counters.

#### Local connectivity execution

`RunLocalConnectivity` uses a typed
`LocalConnectivitySettings` configuration.

The operation qualifies the gateway HTTP service,
gateway DNS over UDP and TCP, gateway DNS through
the system resolver, host DNS over UDP and TCP,
and host DNS through the system resolver.

Direct gateway connections are explicitly source-bound.
System resolver operations use the configured operating
system resolver.

All expected identities are validated before the first
network operation.

Guest interface identity, IPv4 configuration, and default
route observation remain platform lifecycle responsibilities.

#### Capacity phase execution

`RunCapacity` composes the qualified external forwarding
capacity operations and local gateway service probes.

The capacity sequence includes:

1. External TCP and UDP forwarding capacity.
2. Local HTTP connection capacity.
3. Local DNS TCP connection capacity.
4. Local UDP DNS service validation.

The operation requires consistent external and local
Guest source addresses.

The complete probe plan is validated before execution.

Successful guest-side capacity observations do not replace
host-side rejection, admission, cleanup, and metric evidence.

#### Held network flow ownership

`OpenHeldFlow` acquires the first authorized TCP endpoint
and the authorized UDP endpoint.

The acquisition validates an initial correlated DNS
exchange before transferring socket ownership.

The returned `HeldFlow` handle encapsulates both sockets
and accumulated successful DNS counters.

The handle must not be copied after acquisition.
It requires exclusive ownership and does not permit
concurrent operations.

`Counters` provides accumulated successful DNS exchange
counters without exposing the underlying connections.

`HoldForRecovery` observes the held transport until
an explicit coordinating release signal is received.

The coordinating recovery operation is responsible
for independently establishing transport interruption
before requesting release.

An explicit recovery release does not itself constitute
evidence of transport interruption.

`ObserveShutdown` requires independent observation
of TCP termination and UDP unavailability.

Deadline management errors, cancellation, invalid DNS
responses, and ambiguous network errors cannot establish
successful transport termination.

The held flow lifetime is bounded to 600 seconds.
UDP keepalive observations are scheduled at 15-second
intervals from completion of the preceding exchange.

TCP observation uses windows of at most one second.
Neither completed TCP termination nor observed UDP
unavailability is repeatedly probed.

Recovery stops UDP keepalive after observing TCP closure
and awaits the coordinating release request.

A failed or completed lifecycle cannot be restarted
through the same held flow handle.

`Close` releases the owned sockets explicitly and
preserves the successful DNS counters. Repeated release
calls preserve the original release result.

The coordinating caller must await lifecycle completion
before inspecting counters or releasing sockets.

Receipt correlation and managed guest service termination
remain separate responsibilities of the guest handler.

#### Qualification boundary

Native network probe components are implemented and
qualified through deterministic contract regressions,
boundary regressions, DNS fuzzing, repeated race-enabled
tests, and native loopback transport integration tests.

The qualification also includes Windows build compatibility
and canonical native and Windows static analysis.

Windows cross-compilation is not evidence of successful
execution on the production Windows and Hyper-V host.

### Native guest handler implementation

The guest handler is implemented through
`internal/acceptance/guest.Run` and bound to the native
command composition root alongside the host handler.

The handler integrates validated preflight, managed service
ownership, initial connectivity, optional capacity qualification,
managed transport recovery, recovered connectivity, correlated
shutdown, and exclusive TAP evidence publication.

Recovery combines independent interface and DHCP network
observations with classified gateway HTTP observations to
distinguish reachability, explicit unavailability, and
operational failures.

The startup and recovery lifecycle accommodates DHCP address
and route removal while the transport is stopped, without
weakening service ownership or network validation.

Capacity mode retains exclusive ownership of the recovery
held flow until transport interruption has been established.
Service restoration requires acknowledged resource release.

Shutdown coordinates independent transport loss observation
with canonical host and guest receipts. Successful completion
requires qualified counters, socket release, and successful
managed service termination.

Failure cleanup preserves resource ownership and uses bounded
cleanup contexts independently of a cancelled execution context.

Guest and host command dispatch, borrowed stream ownership,
and error propagation are covered by native CLI regressions.

### Integrated development qualification

The host and guest components have been qualified through
independent behavioral regressions, supplementary boundary
regressions, repeated race-enabled execution, loopback
integration tests, and executable dispatch regressions.

The cross-component boundary review additionally examined
host lifecycle and shutdown cancellation, process and socket
acquisition, capacity evidence integrity, and shared
acceptance contracts.

Combined acceptance statement coverage reached 94.8%.
Native and Windows code qualification passed.

This development milestone does not establish complete
behavioral equivalence or successful execution on actual
Windows and Hyper-V environments.

At that development milestone, independent offline
verification, acceptance package integration, and actual
standard and capacity acceptance remained outstanding.

The existing shell and Python acceptance tools remain
available as qualification references.

### Offline verification and native packaging

All three native CLI roles are implemented and
development-qualified.

The host retains a versioned qualification context in
`host-qualification.json` after successful shutdown
coordination. The context records the actual shutdown
expectation, correlated receipts, logging sink identities
and digest, and the capacity baseline when required.

Offline verification independently acquires and validates:

- The complete artifact checksum manifest, declared source
  revision, and required host executable build identities.
- The retained host qualification context and both final
  structured logging sinks.
- Host process exit evidence and shutdown counter correlation.
- The exact host regression and acceptance TAP contracts.
- Guest connectivity, transport recovery, shutdown evidence,
  and the additional capacity evidence when required.

The verifier correlates the guest completion with the
independently observed console digest and requires exact
equality with the completion receipt accepted by the host.

Verification is fail-closed and read-only. It does not launch
the connector, manage guest services, perform network probes,
publish evidence, or return successful partial qualification.

The canonical acceptance package includes the native
Windows/amd64 and Linux/amd64 acceptance executables,
all three public YAML profile examples, existing host
executables and regression binaries, and the retained
reference tooling. All packaged files, except the checksum
manifest itself, are covered by the checksum manifest.

The package is built from a clean committed source state.
Embedded executable metadata and source revision are checked
independently of the declared build metadata.

### Final development integration qualification

The complete standard offline verification path passed
through the actual packaged Linux acceptance executable,
using real Windows build artifacts and synthetic, independently
qualified host and guest evidence.

The integration also rejected an incorrect source revision,
a foreign run identifier, inconsistent completion counters,
missing TAP evidence, changed structured logging evidence,
a noncanonical host TAP description, and a mismatched mode.

Original evidence and artifact contents remained unchanged
during verification.

Combined acceptance statement coverage reached 95.0%.
Race-enabled regressions, Windows build compatibility,
canonical code checks, infrastructure checks, and formatting
checks passed.

This establishes implementation and development integration
readiness, not actual Windows or Hyper-V acceptance.
A complete positive capacity replay, actual standard and
capacity acceptance, and behavioral equivalence remain
outstanding.

Legacy tooling retirement remains conditional on successful
native system qualification.
