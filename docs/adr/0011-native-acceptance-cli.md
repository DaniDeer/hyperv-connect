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
