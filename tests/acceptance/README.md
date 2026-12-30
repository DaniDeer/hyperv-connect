# Hyper-V Acceptance Runbook

## Purpose

This runbook provides reproducible acceptance procedures for
the current hyperv-connect implementation.

Use it after relevant changes to:

- hyperv-connect source code.
- Go and networking dependencies.
- Windows or Hyper-V components.
- Linux kernels and guest networking.
- The guest forwarder.
- Network configuration and integration.

The suite complements automated component and Windows
integration tests.

It does not establish general production readiness.

## Test Levels

| Level | Scope |
| --- | --- |
| Unit | Independent package behavior |
| Component integration | Relay, transport, policy, and lifecycle |
| Windows integration | Native Windows networking and gVisor data path |
| Hyper-V acceptance | Actual Windows-to-Linux connectivity |

All applicable levels should be evaluated after relevant
component updates.

## Prerequisites

- Authorized Windows Hyper-V test host.
- Linux Hyper-V guest.
- Validated or reproducibly built guest forwarder.
- Configured VM identity and network policy.
- Appropriate authorized test endpoints.
- Bash, Python 3, curl, host, ip, awk, grep, `setsid`, `ps`, and coreutils
  on the guest.
- Windows PowerShell 5.1 for automated native host acceptance.
- A configured managed guest service for automated acceptance.
- Authorized sudo access for guest service lifecycle operations.

The acceptance scripts do not configure firewall rules,
VPN settings, TAP interfaces, or organizational proxies.

Guest networking must be prepared separately.

See the [Project README](../../README.md).

## Acceptance Artifacts

| Artifact | Purpose |
| --- | --- |
| `hyperv-connect-host.exe` | Windows host runtime |
| `hyperv-connect-host.test.exe` | Windows host configuration tests |
| `hyperv-connect-gateway.test.exe` | Windows gateway integration tests |
| `hyperv-connect-dependencylog.test.exe` | Windows dependency diagnostic tests |
| `evidence.ps1` | Structured host evidence validation |
| `evidence-test.ps1` | Synthetic evidence regression tests |
| `exit-evidence.ps1` | Process observation and exit report generation |
| `exit-evidence-test.ps1` | Native process exit evidence regression |
| `watch-host-exit.ps1` | Independent host process observer |
| `start-host.ps1` | Controlled host startup |
| `start-guest.sh` | Manual guest startup |
| `host.ps1` | Host acceptance and runtime evidence |
| `guest.sh` | Guest connectivity acceptance |
| `recovery.sh` | Transport interruption and recovery |
| `run-host.ps1` | Automated native host acceptance |
| `run-host-test.ps1` | Host orchestration regression tests |
| `run-guest.sh` | Automated managed guest acceptance |
| `run-guest-test.py` | Guest orchestration regression tests |
| `network-probes.py` | Native TCP and UDP acceptance probes |
| `network-probes-test.py` | Network probe regression tests |
| `recovery-test.py` | Managed recovery regression tests |
| `hyperv-connect-acceptance.exe` | Native Windows/amd64 acceptance CLI |
| `hyperv-connect-acceptance` | Native Linux/amd64 acceptance CLI |
| `host-profile.example.yaml` | Native host acceptance profile |
| `guest-profile.example.yaml` | Native guest acceptance profile |
| `verify-profile.example.yaml` | Native offline verification profile |
| `guest-profile.example.env` | Legacy guest acceptance profile template |
| `host-telemetry.example.yaml` | Host telemetry configuration fragment |
| `capacity-resources.example.yaml` | Deliberately low resource-limit fragment for isolated capacity tests |
| `README.md` | Acceptance runbook |
| `build-info.txt` | Build and dependency metadata |
| `SHA256SUMS` | Artifact integrity manifest |

## Native Go Acceptance Profile Examples

The following versioned profiles describe the native Go
acceptance configuration contract.

| Profile | Purpose |
| --- | --- |
| `host-profile.example.yaml` | Native Windows host acceptance |
| `guest-profile.example.yaml` | Native Linux guest acceptance |
| `verify-profile.example.yaml` | Offline evidence verification |

The examples contain illustrative paths, source revision,
and test endpoints.

Copy profiles into an operator-controlled local directory.
Replace all environment-specific settings before use.

Do not commit local profiles or acceptance evidence.

The profile examples are qualified through the public
Go profile loading and decoding interfaces.

The native Go host handler is implemented, including artifact
verification, regression execution, runtime qualification,
controlled shutdown, and TAP report publication.

The native Go guest handler is implemented, including validated
preflight, managed service lifecycle, initial and recovered
connectivity, capacity qualification, transport recovery,
correlated shutdown, and TAP report publication.

All three native handlers and their CLI bindings have passed
development qualification, including race-enabled component
tests and supplementary boundary regressions.

The canonical package includes both native acceptance
executables and all three public YAML profile examples.

### Native CLI Invocation

Build the acceptance package from a clean committed source
state using `scripts/build-acceptance.sh`.

Verify the supplied checksum manifest after extracting the
package. Prepare operator-controlled copies of the example
profiles before starting acceptance.

The native Windows host entry point is:

```powershell
.\hyperv-connect-acceptance.exe host --profile host-profile.local.yaml
```

The native Linux guest entry point is:

```bash
./hyperv-connect-acceptance guest --profile guest-profile.local.yaml
```

The offline verification entry point on Linux is:

```bash
./hyperv-connect-acceptance verify --profile verify-profile.local.yaml
```

These are invocation contracts, not a replacement for the
actual system qualification procedure.

### Native Guest Network Lifecycle

Before starting the native guest handler, the persistent
managed TAP interface must exist and the fixed
`hyperv-connect.service` must be cleanly stopped.

The service must remain installed and loadable. Do not
disable the declaratively managed service.

The guest may have no carrier, no assigned IPv4 address, and
no default route while the transport is stopped.

Keep the operating system's existing declarative DHCP
configuration. Do not assign a static address or add a
manual route to satisfy acceptance prerequisites.

The native handler starts the owned service, waits for the
expected address and default route, and validates gateway
HTTP readiness within its existing bounded deadline.

Recovery also supports loss and subsequent restoration of
DHCP configuration. Only independently observed network
state or classified HTTP observations establish transport
availability. Operational errors remain failures.

The expected address and gateway in the guest YAML profile
are validation parameters, not configuration operations.

### NixOS Managed Service Executable Prerequisites

Native guest acceptance independently validates the fixed
system executable paths before service acquisition.

On NixOS, the root-owned `/nix/store` directory with sticky
`1775` permissions is supported. All subsequent filesystem
components must satisfy the executable trust contract.

Do not change Nix store permissions or substitute
operator-controlled executable paths.

If guest execution fails before the evidence directory is
created, investigate preflight prerequisites before
repeating acceptance. Preserve existing evidence and
complete controlled runtime cleanup before another run.

### Rejected Transport Admission During Acceptance

A rejected transport connection does not by itself establish
an acceptance failure or successful connectivity.

The native host listener may return to its waiting state
after rejecting an unauthorized or invalid transport peer.
Acceptance independently requires a subsequent authorized
runtime connection and the complete connectivity evidence.

Do not modify VM authorization policies to accommodate
rejected connections during acceptance.

### Offline Verification Evidence

The verification profile identifies the artifact directory,
host evidence directory, guest evidence directory, and
expected complete source revision.

The artifact directory contains the complete checksum-verified
acceptance package, including `SHA256SUMS` and `build-info.txt`.

The host evidence directory contains:

- `host-qualification.json`.
- The configured final console and managed logging files.
- The corresponding console exit report ending in `.exit.json`.
- `host-regression.tap` and `host-acceptance.tap`.

Standard guest evidence contains:

- `network-initial.log` and `guest.tap`.
- `recovery.tap`.
- `network-recovered.log` and `guest-recovered.tap`.
- `network-shutdown.log`.

Capacity mode additionally requires `network-capacity.log`
and `network-hold.log`, together with the retained and
independently verified host capacity baseline.

The verifier checks both structured host logging sinks,
process exit, exact TAP contracts, guest network evidence,
run identity, console digest, and exact completion receipt
correlation.

Successful verification returns exit code 0. Evidence or
execution failures return exit code 1. Invalid invocations
or profiles return exit code 2.

Offline verification does not modify the supplied files,
start processes, manage services, or perform live probes.

### Development Qualification Status

Standard offline verification passed end-to-end through
the actual packaged Linux executable with real Windows
artifacts and independently qualified synthetic runtime
evidence. Seven negative integration cases also passed.

Actual standard and capacity acceptance on Windows and
Hyper-V, complete positive capacity replay, and behavioral
equivalence are still required.

The native Go handlers do not yet replace the complete
legacy acceptance procedure. The existing reference scripts
and the following acceptance procedures remain applicable
during migration.

## Automated Native Acceptance

The automated procedure is the preferred entry point for
repeated native observability acceptance.

It coordinates the existing host and guest acceptance
components without introducing a separate management
service or additional network listeners.

The procedure requires a managed NixOS guest with an
existing hyperv-connect.service configuration.

The manual procedures below remain available for
diagnosis, compatibility testing, and reference.

### Prepare the Acceptance Package

Execute the canonical quality gates from the repository
root before building the acceptance package.

```sh
nix develop --no-update-lock-file --command ./scripts/verify-all.sh

nix develop --no-update-lock-file --command ./scripts/build-acceptance.sh
```

The source tree must be clean and committed.

Record the full source revision and archive SHA256.

Transfer the archive to the Windows host and the guest
using an approved transfer mechanism.

Use a fresh dedicated acceptance directory for every run.

Verify the archive SHA256 against the recorded value
before extraction. Verify the extracted artifacts against
SHA256SUMS before execution.

On the Linux guest, verify the extracted package using:

```sh
sha256sum -c SHA256SUMS
```

The Windows host orchestrator verifies the required
artifacts and source revision during preflight.

The expected source revision must be obtained from the
qualified source tree, not solely from the archive itself.

### Prepare Local Profiles

On Windows, copy the existing authorized host
configuration into the acceptance directory as
config.local.yaml.

Merge the telemetry configuration from
host-telemetry.example.yaml into the local configuration.

Preserve the existing VM identity, connections, network
configuration, and explicit forwarding policies.

The managed file log must be host-managed.jsonl.

The telemetry fragment is not a standalone host
configuration.

For native capacity scenarios, create a second host
configuration from the same authorized configuration and
merge `capacity-resources.example.yaml`. Keep this low
limit configuration separate from the normal acceptance
configuration. Make a separate guest profile copy named
`guest-capacity.local.env`; retain the same explicitly
authorized endpoints and guest identity. Keep both local
files outside version control and Nix source snapshots.

The fragment sets the TCP, UDP, HTTP, and DNS connection
limits to one (TCP in-flight is two). These limits are
test-only. Use capacity mode below with the matching host
configuration. The regular acceptance mode remains
available and does not require the low-limit fragment.

On the guest, prepare a local acceptance profile:

```sh
cp guest-profile.example.env guest-profile.local.env
chmod 600 guest-profile.local.env
```

Replace all environment-specific example values with
the actual authorized acceptance parameters.

The example documentation addresses are placeholders
and must not be used as real acceptance destinations.

The profile is trusted Bash configuration and is sourced
by the guest orchestrator. Review it before execution.

Use canonical IPv4 CIDR notation for GUEST_ADDRESS.
The interface name must satisfy the managed guest
interface naming contract.

Keep the local profiles outside version control.

Before running acceptance, perform the native host
reference checks described under External Forwarding
Acceptance.

Verify that the authorized destinations are reachable
from the Windows host and that negative policy tests
use appropriate reference destinations.

Do not change organizational network policies, firewall
rules, VPN settings, or proxy configuration to make
acceptance pass.

### Resource Configuration Upgrade and Rollback

Before deploying a host version accepting configurable
runtime resources:

1. Retain the previous host executable and its
   matching validated configuration.
2. Preserve their source provenance and integrity evidence.
3. Deploy the updated host before using the optional
   resources configuration section.
4. Verify startup and guest connectivity.

Older host versions reject the resources section as an
unknown configuration field.

If rollback is required:

1. Stop the updated host and allow runtime cleanup.
2. Preserve a local copy of the current authorized
   configuration.
3. Prepare a separate rollback configuration from the
   current configuration by removing the unsupported
   resources section.
4. Preserve current VM identities, network policy, DNS
   settings, and telemetry settings, including approved
   changes made after deployment.
5. Compare against the retained pre-upgrade configuration
   as a compatibility reference. Do not restore outdated
   authorization or operational settings.
6. Validate the candidate configuration using the
   previous host configuration loader in an isolated
   non-production environment, as described below.
7. Confirm acceptance of the previous version's resource
   admission limitations.
8. Restore the previous executable and start it with the
   validated rollback configuration.
9. Verify authorized connectivity and policy enforcement.

Abort rollback if the previous implementation cannot
preserve the current security or operational requirements.

Do not start an older executable with a configuration
created exclusively for the updated host.

Keep rollback configuration files local and exclude
environment-specific configuration from public evidence.

#### Offline Rollback Configuration Validation

Use an isolated, trusted development environment without
access to the production Hyper-V service.

Extract the exact source revision corresponding to the
retained previous executable into a disposable directory.
Verify the revision against the retained build provenance
and use its pinned development toolchain.

In that source tree, create a temporary file named
cmd/host/rollback_candidate_test.go:

```go
package main

import (
    "os"
    "testing"
)

func TestRollbackCandidate(t *testing.T) {
    path := os.Getenv("HVC_ROLLBACK_CONFIG")
    if path == "" {
        t.Fatal("rollback configuration path is required")
    }

    if _, err := loadHostConfiguration(path, "", ""); err != nil {
        t.Fatal("rollback configuration rejected")
    }

    t.Log("PASS: Previous host configuration loader accepted candidate")
}
```

Keep the rollback candidate in a separate private
directory outside the extracted source tree.

Restrict access to the candidate configuration and
its containing directory.

Do not place environment-specific configuration files,
credentials, or links to these files inside the
extracted source tree.

Evaluating a path-based Nix flake may copy the source
tree into the shared, readable Nix store.

Set HVC_ROLLBACK_CONFIG to the absolute path of the
locally retained rollback candidate outside that tree.

Run the configuration-only test from the previous source
tree:

```sh
nix develop --no-update-lock-file --command \
    go test -count=1 -v ./cmd/host \
    -run '^TestRollbackCandidate$'
```

Require a successful result before continuing.

This test invokes the previous host configuration loader,
including strict decoding, policy compilation, telemetry
validation, and authorized VM assignment checks.

It does not invoke the host entry point, acquire logging
sinks, or create a Hyper-V service listener.

Launching the previous host executable is not a
configuration-only validation method: its normal startup
opens the Hyper-V listener.

Configuration validation does not replace the required
post-restart connectivity and policy enforcement checks.

Remove the temporary test file and securely retain or
dispose of local configuration copies. Do not publish
environment-specific configuration or diagnostic details.

### Start the Windows Host Orchestrator

Open Windows PowerShell 5.1 in the extracted acceptance
directory.

Replace FULL_SOURCE_REVISION with the recorded full
40-character Git revision.

```powershell
.\run-host.ps1 `
    -ConfigPath "config.local.yaml" `
    -ExpectedRevision "FULL_SOURCE_REVISION" `
    -HostLog "host-acceptance.log" `
    -HostFileLog "host-managed.jsonl"
```

The host orchestrator performs package integrity checks,
source revision verification, native regression tests,
host startup, and independent process observation.

It starts the host launcher and exit observer in
separate PowerShell processes.

Wait until the orchestrator reports that the guest
acceptance orchestrator may be started.

Do not start a second host runtime or exit observer.

### Start the Managed Guest Orchestrator

Open a terminal in the extracted acceptance directory
on the NixOS guest.

The managed hyperv-connect.service must be loaded,
inactive, dead, and have a successful service result
before starting acceptance.

An active, transitional, missing, or failed service
does not satisfy the acceptance preflight.

The orchestrator owns the service lifecycle for the
duration of the acceptance run. During shutdown preparation,
the guest waits up to 300 seconds for the host's fresh
inactive TCP and UDP baseline nonce. It then admits and
validates both shutdown flows, prints one `SHUTDOWN-READY`
receipt, and keeps both flows active with bounded UDP DNS
keepalives. Copy that receipt into the host when requested.
The host starts its separate 30-second network-evidence
deadline only after accepting the current nonce-bound receipt.
The guest has no direct host signaling channel.

```sh
bash ./run-guest.sh \
    ./guest-profile.local.env \
    ./native-acceptance
```

The report directory must not already exist.

The guest orchestrator validates its profile, requests
sudo authorization, starts the managed service, and
waits for gateway connectivity.

It performs the initial network checks, UDP idle
recovery, managed transport recovery, recovered
network checks, and shutdown preparation.

Do not start a separate guest forwarder or manually
restart the managed service during the procedure.

### Automated Native Capacity Sequence

Run this mode only with the separate host configuration
that merges `capacity-resources.example.yaml` and the
matching `guest-capacity.local.env`. Keep the test limits
and authorized endpoint policy local and unchanged by the
orchestrators. The host command requires fresh same-runtime
capacity rejection events and metrics; a guest-side timeout
alone does not pass.

When a successful TCP probe follows a completed connection,
the guest permits at most eight connection attempts within a
ten-second deadline. A refusal is only a reason to retry; the
probe passes only after a real TCP connection succeeds. Other
socket errors fail immediately. The host separately requires
the corresponding successful flow completion. This handles
the short interval between the gateway logging `flow.closed`
and releasing its session slot without treating a rejected
probe as success.

On the Windows host, use a unique pair of evidence files:

```powershell
.\run-host.ps1 `
    -ConfigPath "config.capacity.local.yaml" `
    -ExpectedRevision "FULL_SOURCE_REVISION" `
    -HostLog "host-capacity-2026-12-21.log" `
    -HostFileLog "host-capacity-2026-12-21.jsonl" `
    -RequireCapacity
```

Use the actual qualification date in the filenames and
never reuse existing evidence. The host asks you to start the
guest orchestrator and waits for initial policy and UDP idle
evidence. It then captures a fresh per-protocol counter
baseline from the original runtime after a post-idle snapshot
confirms the initial UDP readmission. Capacity probes wait for
that re-admitted UDP flow to expire before making their
attempts, so baseline counts are not attributed to capacity.

On the NixOS guest, use a new report directory:

```sh
bash ./run-guest.sh \
    ./guest-capacity.local.env \
    ./capacity-2026-12-21 \
    capacity
```

After recovery and the recovered connectivity probes, the
guest waits for the host while the host captures an inactive
same-runtime baseline. The host prints a random 32-character
nonce only after validating that baseline. Enter that exact
nonce in the guest within 300 seconds. The guest probes do not
start before this authorization; missing, malformed, or late
input fails and the guest attempts bounded service cleanup.
This checkpoint is used in both standard and capacity modes.

The host may wait up to 90 seconds for the fresh inactive
baseline, including expiration of a guest UDP flow. Keep both
orchestrators running during this wait. The 300-second human
receipt deadline is separate from the 30-second same-runtime
active-flow evidence deadline that follows the guest receipt.

The capacity sequence performs authorized TCP and UDP
admission probes, confirms the extra attempts were rejected
by same-runtime host events and metric deltas, keeps both
accepted flows active through a fresh periodic snapshot,
checks TCP release and readmission, and waits for UDP idle
expiration before readmission. Standard-mode authorized TCP
probes remain single-attempt operations. In capacity mode, only the subsequent authorized
TCP probes in the initial and recovered phases may retry a
refused connection within the bounded readmission deadline.
The first authorized connection, policy rejection probes,
and synchronized hold and shutdown probes remain single-attempt
operations.

Host evidence distinguishes intentional saturation from
readmission retries using a qualifying same-runtime saturation
snapshot and exact metric deltas. Concurrent flow completion
ordering does not independently establish admission or slot
release. Successful readmission requires a real connection,
completed flow evidence, and a later same-runtime periodic
snapshot with zero active TCP sessions and exact request and
rejection deltas. It also checks the local HTTP
connection limit and waiting-request admission, DNS TCP
connection limit and waiting-request admission, and local
DNS UDP connectivity. Local gateway traffic uses direct
sockets and `curl --noproxy '*'`; proxy environment variables
are bypassed only for these local probes.

In capacity mode, the recovery hold runs in an owned process
group containing the probe and evidence logger.

After observing the managed transport interruption, the
recovery procedure requests explicit release of the original
hold through a fresh local `recovery-hold.release` marker.
The hold stops sending keepalives, closes both owned sockets,
and writes `recovery-hold.release.ack` only after successful
socket closure.

The managed service is restarted on the successful recovery
path only after this acknowledgement is validated. The wait
is bounded to ten seconds or the configured recovery timeout,
whichever is shorter. Missing, invalid, or pre-existing release
evidence cannot establish successful recovery.

This synchronization prevents an old guest UDP hold from
sending keepalives into a newly established runtime when
the original TCP socket has not received a terminal closure
notification. It does not replace host-side evidence of
simultaneously active flows, transport interruption, flow
cancellation, or successful recovered networking.

Failure, interrupt, or cancellation terminates and reaps the
owned process group before cleanup returns; guest service
cleanup is still attempted if probe cleanup reports a problem.
Service restoration on a failed recovery path does not
constitute successful acceptance.

The release synchronization is automatic and applies only
to the capacity recovery hold. Standard recovery and final
shutdown receipt synchronization remain unchanged.

During final shutdown, the guest creates its readiness receipt
only after TCP and UDP admission and a valid UDP DNS exchange.
It keeps those probes active and sends periodic bounded DNS
keepalives. Paste the receipt into the host. Once the host
confirms a fresh same-runtime snapshot with both protocols
active, press Ctrl+C once in the Windows host launcher window.
Do not interrupt the host orchestrator or independent exit
observer. The guest waits for both flow closures, emits a
completion receipt with its transfer counters, and stops its
service. Paste the final `GUEST-ACCEPTED` receipt into the
host. The host requires successful guest acceptance as well
as host acceptance, compares guest transfer evidence with the
cancelled UDP flow in both host logs (allowing at most one
in-flight request/response at termination), and verifies final
zero-active metrics and the independent process exit report.
This evidence is correlated but does not uniquely identify a
flow if unrelated authorized traffic is also present.

The capacity mode may take several minutes because it waits
for the configured UDP idle timeout. It validates the
configured test limits; it is not throughput, long-duration,
or production maximum-capacity qualification.

The standard sequence remains available by omitting
`-RequireCapacity` and the third `capacity` argument from
the corresponding commands above. Do not mix the standard
configuration with capacity mode.

### Synchronization Checkpoints

The original automated sequence was successfully qualified
on 2026-12-18 at revision `dfb23c0`.

The strengthened validation and synchronization sequence
was successfully requalified on 2026-12-20 at revision
`c42c3ed`.

Both host and guest orchestration completed successfully,
including correlated UDP shutdown evidence in both
structured logging sinks.

Those qualification records describe runs at revisions
`dfb23c0` and `c42c3ed`; retain their source packages and
validators when reviewing that evidence. The current
orchestrators retain the independent process observer, host
evidence checks, bounded UDP keepalive, and guest service
ownership, and add nonce-bound guest readiness and completion
receipts. Historical evidence remains validated with the
source revision, acceptance package, and validator that
produced it.

In capacity mode, the host requires both TCP and UDP
requests and active metrics from a fresh same-runtime
snapshot before that Ctrl+C action. The guest waits for
both flows to close and then stops the service it owns.
Successful completion still requires final host evidence,
zero active TCP and UDP flows, the independent exit report,
and the clean guest service state below.

### Successful Completion

Both orchestrators must report successful completion.

The independent host exit report must record exit
code zero and the SHA256 of the closed console log.

The guest orchestrator verifies the final service state
before reporting successful completion.

The state can also be inspected independently:

```sh
systemctl show hyperv-connect.service \
    -p LoadState -p ActiveState -p SubState -p Result
```

The expected state is loaded, inactive, dead, and successful.

The final host report permits only the three explicit
Windows regression skips because those suites have
already passed in the same orchestration run.

The guest connectivity reports permit only the two
explicit external TCP skips because those checks are
performed by the dedicated network probes.

All other required acceptance checks must pass.

The upstream UDP DNS probe demonstrates authorized
bidirectional DNS transport using an expected
NXDOMAIN response.

The probe validates the response transaction identity,
flags, question name, question type and class, and
structural completeness of the DNS message.

It does not implement a general-purpose DNS resolver
or establish successful public DNS resolution.

### Failure Handling

Do not continue to shutdown authorization when its
required host evidence is missing or a preceding check fails.

A timeout, unexpected process exit, failed probe,
invalid report, or failed integrity check invalidates
the acceptance run.

Preserve all generated evidence.

If the host is still running, stop any optional live
console log monitor and request graceful shutdown
using Ctrl+C in the host launcher window.

Leave the independent exit observer running until host
termination or its bounded observation timeout.

Do not use forced process termination as a substitute
for successful graceful shutdown acceptance.

The guest orchestrator attempts to stop the service
it owns when acceptance fails.

If sudo authorization has expired or cleanup fails,
verify the service state and perform authorized manual
cleanup:

```sh
sudo systemctl stop hyperv-connect.service
systemctl is-active hyperv-connect.service
```

The expected final service state is inactive.

The orchestrator refreshes sudo authorization before
recovery and regular guest shutdown. Unexpected failure
cleanup may still require manual authorization.

Managed recovery includes service startup within the
configured gateway recovery time budget. Connectivity
observed after that deadline is not a successful recovery.

Bounded failure cleanup and service restoration may
continue beyond the observation deadline.

Use a fresh acceptance directory for a subsequent run.
Do not overwrite or reuse failed-run evidence.

### Automated Acceptance Evidence

Historical acceptance evidence is tied to the exact source
revision, acceptance package, and validator that produced
it. Validate historical records with those corresponding
artifacts and rules. The current validator intentionally
requires classified dependency diagnostics for current
acceptance; do not weaken it or reinterpret older evidence
that predates that classification. Preserve historical
qualification records unchanged.

Preserve the following Windows artifacts:

- build-info.txt
- SHA256SUMS
- host-regression.tap
- host-acceptance.tap
- host-acceptance.log
- host-managed.jsonl
- host-acceptance.log.exit.json
- host-acceptance.log.observer.ready

Preserve the following guest report artifacts:

- guest.tap
- network-initial.log
- recovery.tap
- guest-recovered.tap
- network-recovered.log
- network-shutdown.log, including the actual shutdown receipt

Record the source revision, archive SHA256, relevant
Windows and Linux versions, and overall acceptance
result together with the evidence.

Local profiles and raw evidence may contain sensitive
environment-specific information.

Follow the Evidence Handling requirements below.

## Manual Acceptance Reference

The following procedures document the individual
acceptance components and their manual execution.

Use them for targeted diagnosis and compatibility
testing rather than repeating them after every
successful automated acceptance run.

## 1. Build and Internal Regression

Execute the complete canonical quality gate from
the repository root before native acceptance.

```sh
nix develop --no-update-lock-file --command ./scripts/verify-all.sh
```

Stop the acceptance procedure if a required
quality gate fails.

## 2. Build Metadata

Native acceptance requires a clean committed
source state.

The packaging script records the source revision,
Git tree identity, Go toolchain, module graph,
target platform, and host binary build metadata.

A Git revision alone is insufficient to identify
a modified working tree.

## 3. Package Artifacts

Build the Windows acceptance package using:

```sh
nix develop --no-update-lock-file --command ./scripts/build-acceptance.sh
```

The resulting archive is stored under dist/:

- hyperv-connect-acceptance-REVISION.tar.gz

Replace REVISION with the recorded short source revision.

The archive contains the host executable, three Windows
test executables, acceptance scripts, structured evidence
tooling, build metadata, and the checksum manifest.

Record the archive SHA256 and transfer the archive
to the Windows host through an approved mechanism.

Do not include environment-specific configuration
or secrets in the acceptance archive.

## 4. Windows Deployment

Stop the previous host process before replacing its binaries.

Extract the archive into a dedicated local test directory:

```powershell
tar.exe -xzf .\hyperv-connect-acceptance-REVISION.tar.gz
```

Verify transferred artifact integrity:

```powershell
Get-Content .\SHA256SUMS | ForEach-Object {
    $expected, $file = $_ -split '\s+', 2

    $actual = (Get-FileHash `
        -LiteralPath $file.Trim() `
        -Algorithm SHA256).Hash

    if ($actual -ne $expected) {
        throw "SHA256 mismatch: $file"
    }

    Write-Host "[PASS] $file"
}
```

The checksum manifest verifies transfer integrity.

It does not establish the authenticity of an untrusted
artifact source.

Validate all PowerShell acceptance scripts before execution:

```powershell
Get-ChildItem -Filter "*.ps1" | ForEach-Object {
    $tokens = $null
    $parseErrors = $null

    $null = [System.Management.Automation.Language.Parser]::ParseFile(
        $_.FullName,
        [ref]$tokens,
        [ref]$parseErrors
    )

    if ($parseErrors.Count -ne 0) {
        $parseErrors | Format-List
        throw "Invalid acceptance script syntax."
    }
}
```

Execute both PowerShell evidence regression suites:

```powershell
.\evidence-test.ps1
.\exit-evidence-test.ps1
```

All evidence regression checks must pass before starting
native runtime acceptance.

The exit evidence regression observes real Windows child
processes without requiring a Hyper-V guest.

## 5. Windows Regression

Set the expected binary hashes using the trusted build
manifest from the build environment.

The regression parameters require the expected SHA256
values for the host executable, host test executable,
gateway test executable, and dependency diagnostic
test executable.

Obtain these values from the verified build manifest
before invoking the host acceptance script.

```powershell
.\host.ps1 `
    -ExpectedHostSHA256 $expectedHostHash `
    -ExpectedTestSHA256 $expectedTestHash `
    -ExpectedGatewayTestSHA256 $expectedGatewayTestHash `
    -ExpectedDependencyTestSHA256 $expectedDependencyTestHash `
    -ReportPath ".\host-regression.tap"
```

Runtime evidence and lifecycle checks are intentionally
skipped during this phase.

All three Windows regression suites must pass before continuing.

## 6. Start the Host Runtime

Prepare a local declarative configuration with the intended
VM identity, network profile, and authorized test scope.

The structured native acceptance profile requires one
authorized VM and both external forwarding protocols.

Add the following telemetry configuration to the existing
local configuration:

```yaml
telemetry:
  logging:
    console:
      enabled: true
      level: info
    file:
      path: host-managed.jsonl
      level: info
  metrics:
    output: local
    interval: 10s
    onShutdown: true
```

Do not replace the existing connections and policy sections.

Both logging sinks must use INFO severity for this
acceptance profile.

Use a fresh dedicated acceptance directory and verify
that the selected managed log file does not exist.

Start the runtime using the packaged startup script:

```powershell
.\start-host.ps1 `
    -ConfigPath config.yaml `
    -LogPath host-acceptance.log
```

In a separate PowerShell session, observe the runtime log:

```powershell
Get-Content .\host-acceptance.log -Tail 20 -Wait
```

This optional log monitor must be stopped before
requesting host shutdown so that it does not retain
an open handle to the console evidence file.

Do not stop the independent exit observer.

The startup script preserves direct stdout and stderr
redirection.

An independent process observer records native process
termination and generates the hash-bound exit report.
Start the observer before requesting controlled shutdown.

Do not use PowerShell output pipelines for the host
process. Pipelines may lose final shutdown evidence.

Use fresh console and managed file outputs for each run.

Do not allow file rotation to split the evidence during
this controlled acceptance scenario.

## 7. Prepare the Guest

Transfer `guest.sh` and `recovery.sh` to the guest.

Verify their hashes against the trusted build manifest.

```sh
chmod +x guest.sh recovery.sh

bash -n guest.sh
bash -n recovery.sh
```

Prepare the persistent TAP interface, guest connector,
IPv4 configuration, and DNS integration as documented
in the [Project README](../../README.md).

Keep the guest forwarder running in a separate shell.

### Managed NixOS Guest

For declaratively managed NixOS guests, use the existing
managed hyperv-connect service.

Do not start a second manual forwarder while the managed
service owns the TAP interface.

For a guest configured with hvconnect0, verify readiness:

```bash
systemctl is-active hyperv-connect.service
ip -br link show dev hvconnect0
ip -br -4 addr show dev hvconnect0
ip -4 route show dev hvconnect0
```

The configured interface name and network identity
belong to the consuming platform.

Use the configured interface name in guest acceptance:

```bash
GUEST_INTERFACE=hvconnect0 bash guest.sh
```

Configure the applicable authorized external test
parameters before executing full acceptance.

For managed service recovery, start the recovery probe,
stop the managed service, wait for the observed transport
interruption, and then start the managed service again
using the authorized service administration procedure.

Do not manage the same interface concurrently through
the manual startup script and the NixOS service.

## 8. Guest Acceptance

### Configuration

| Environment variable | Default |
| --- | --- |
| `GUEST_INTERFACE` | `tap0` |
| `GATEWAY_IP` | `192.168.127.1` |
| `GUEST_ADDRESS` | `192.168.127.2/24` |
| `GATEWAY_NAME` | `gateway.hyperv-connect.test` |
| `TEST_FQDN` | Unset |
| `EXPECTED_IPV4` | Unset |
| `TEST_ALLOWED_URL` | Unset |
| `EXPECTED_HTTP_STATUS` | `200` |
| `TEST_DENIED_URL` | Unset |
| `ACCEPTANCE_REPORT` | `guest-acceptance.tap` |

Configure authorized external endpoints locally.

The negative TCP endpoint must be outside the permitted
connector policy.

The positive endpoint must have a known expected HTTP
response status.

For a complete external TCP acceptance run, configure
all external test parameters.

Unset optional parameters result in skipped checks.

### Execution

```sh
bash guest.sh
```

The script verifies:

- Guest interface availability.
- Expected IPv4 configuration.
- Default route through the virtual gateway.
- Local HTTP connectivity.
- Local DNS over UDP and TCP.
- Guest system resolver integration.
- Native host address resolution.
- Authorized external HTTP connectivity.
- Rejection of a disallowed TCP connection.

Review the generated report:

```sh
cat guest-acceptance.tap
```

A full configured acceptance run contains twelve checks.

A failed TCP connection alone does not establish that the
connector rejected the destination.

Host-side policy evidence is required.

The address and route checks establish the configured
network state, not the DHCP transaction mechanism itself.

## 9. Transport Recovery

Keep the Windows host running.

In a separate guest shell:

```sh
RECOVERY_TIMEOUT=120 \
ACCEPTANCE_REPORT="recovery-acceptance.tap" \
bash recovery.sh
```

After the script confirms initial connectivity:

1. Stop the guest forwarder using Ctrl+C.
2. Wait until the script observes interrupted connectivity.
3. Restart the guest forwarder with the same persistent TAP.
4. Confirm restored connectivity.

Review the report:

```sh
cat recovery-acceptance.tap
```

All three recovery checks must pass.

The host log must establish cleanup of the previous runtime
before the replacement runtime is initialized.

The observed recovery duration includes manual intervention
and probe timing. It is not a performance benchmark.

## 10. Controlled Host Shutdown

Keep the guest forwarder connected after successful
transport recovery.

Repeat both authorized TCP connectivity probes and
the authorized external UDP probe on the recovered runtime.

Start the independent process observer in a separate
PowerShell session before establishing the final UDP flow:

```powershell
.\watch-host-exit.ps1 `
    -ConfigPath config.yaml `
    -LogPath host-acceptance.log
```

Use the same configuration, executable, and console log
filenames as the host startup script.

The observer verifies the executable and launcher identity
and acquires a process handle before reporting readiness.
The default observation timeout is five minutes.

Wait for the observer to report READY before proceeding.

The guest orchestrator establishes authorized TCP and UDP
flows together and keeps the UDP flow active with bounded
DNS keepalives.

The host orchestrator requires a fresh same-runtime periodic
snapshot showing exactly one active TCP and one active UDP
flow after the new flow request counters advance.

Stop any optional Get-Content -Wait log monitor first.

Request controlled shutdown before the flow expires
using Ctrl+C in the host startup terminal.

Do not interrupt the independent process observer.

The runtime must terminate admitted flows and release
network resources before final telemetry collection.

Required shutdown evidence includes:

- Ordered runtime shutdown steps.
- TCP and UDP cancellation evidence for the held flows.
- Final runtime metric snapshots.
- Zero active TCP and UDP flows.
- Zero remaining active runtime handlers.
- Runtime cleanup completion.
- Final host.stopped event.
- Successful native process exit.

Expected transport interruption during controlled
shutdown is not independently a lifecycle failure.

The console log must be finalized before calculating
its checksum.

The independent observer records the actual process exit
code and console SHA256 in host-acceptance.log.exit.json.

It waits for the console log to become exclusively readable
before calculating the checksum and does not overwrite an
existing report.

If the observer fails, times out, or does not generate
the report, successful process exit has not been
automatically established.

Do not manufacture a replacement exit report.

## 11. Final Host Evidence

After the host has stopped:

```powershell
.\host.ps1 `
    -HostLog ".\host-acceptance.log" `
    -HostFileLog ".\host-managed.jsonl" `
    -HostExitReport ".\host-acceptance.log.exit.json" `
    -ExpectedHostSHA256 $expectedHostHash `
    -ExpectedTestSHA256 $expectedTestHash `
    -ExpectedGatewayTestSHA256 $expectedGatewayTestHash `
    -ExpectedDependencyTestSHA256 $expectedDependencyTestHash `
    -RequireRecovery `
    -RequireShutdown `
    -SkipRegression `
    -ReportPath ".\host-acceptance.tap"
```

The structured acceptance validator establishes:

- Consistent host process and opaque VM identities.
- Distinct and ordered runtime identities.
- Cleanup of the original runtime before recovery.
- Complete internal service lifecycles.
- Ordered runtime shutdown.
- TCP and UDP flow and policy evidence.
- Final flow metrics and transfer accounting.
- Matching critical console and managed file events.
- Successful process exit bound to the console evidence.

Both runtime connections must contain at least two
successful TCP flows and bidirectional UDP transfer.

The original runtime must contain TCP and UDP policy
rejections and an expired UDP flow with at least three
sent and received datagrams.

The recovered runtime must contain an active UDP
snapshot and cancellation evidence with bidirectional
transfer during controlled shutdown.

The validator requires the complete controlled recovery
and shutdown profile when runtime evidence is supplied.

Guest probes and policy configuration remain necessary
to associate forwarding evidence with specific approved
or denied test destinations.

Review the final report:

```powershell
Get-Content .\host-acceptance.tap
```

Regression is skipped here because it was executed
separately before runtime acceptance.

Do not combine unrelated runtime logs or exit reports
to manufacture a successful acceptance sequence.

## External Forwarding Acceptance

The external forwarding acceptance scope includes both
TCP and UDP.

Use only destinations approved for the test environment.

Private endpoint configuration and unsanitized test
evidence must remain outside the public repository.

### Native Host Reference

Before evaluating connector policy decisions, establish
that the selected TCP and UDP test destinations are
reachable directly from the Windows host.

A destination unavailable from the host is not suitable
as the sole negative connector policy test.

### TCP Acceptance

Verify:

- Successful connections to explicitly authorized TCP destinations.
- Rejection of a destination excluded by the TCP policy.
- Structured TCP policy rejection evidence.
- Successful closure of authorized TCP flows.
- Expected transfer accounting where payloads are exchanged.

Connection refusal or timeout alone does not establish
a connector policy rejection.

### UDP Acceptance

Use an authorized UDP service with a known response
contract.

An approved DNS server is suitable for validating
bidirectional datagram forwarding.

Verify:

- Multiple successful requests using the same guest UDP socket.
- Expected response association and content.
- Rejection of a destination excluded by the UDP policy.
- Structured UDP policy rejection evidence.
- Outbound and inbound datagram accounting.
- Outbound and inbound byte accounting.
- Flow expiration after the configured idle timeout.
- Release of the active flow slot.
- Subsequent communication using the same guest network tuple.

A valid DNS error response demonstrates datagram delivery
but does not demonstrate successful name resolution.

Positive enterprise namespace resolution requires its
own acceptance scenario.

### Structured Runtime Evidence

Evaluate machine-readable forwarding events:

| Event | Required evidence |
| --- | --- |
| flow.rejected | Expected protocol and policy rejection reason |
| flow.closed | Expected protocol and termination outcome |
| metrics.snapshot | Consistent protocol-specific flow and transfer accounting |

The structured audit schema intentionally omits
destination addresses from these events.

Use isolated test phases, recorded test intervals,
and controlled endpoint configuration to correlate
guest results with host evidence.

A rejection event without a corresponding controlled
test does not establish rejection of a particular
destination.

Record the initial and final counters when validating
flow accounting.

Periodic snapshot output must be enabled explicitly
when required for acceptance.

Configured shutdown collection should be evaluated
after admitted handlers have drained.

## Acceptance Criteria

The applicable acceptance run is successful when:

- Required Go regression tests pass.
- Windows integration tests pass.
- Both PowerShell evidence regression suites pass.
- Artifact integrity verification passes.
- All required guest connectivity checks pass.
- Expected policy authorization and rejection are observed.
- Transport recovery succeeds.
- Runtime cleanup completes.
- No active handlers or flows remain after shutdown.
- Console and managed file evidence is consistent.
- The host process terminates cleanly with exit code zero.
- No required acceptance checks are skipped.

Optional checks may be skipped only when outside the
explicitly defined acceptance scope.

Record skipped and failed checks rather than silently
excluding them.

## Native Performance Qualification

### Purpose and Scope

The performance qualification complements functional acceptance.
It does not replace the structured observability acceptance.

The native qualification consists of two complementary measurements:

- Integrated forwarding benchmarks on Windows, using isolated
  native loopback endpoints and simulated guest transport.
- Actual Hyper-V transport performance using the isolated TCP
  streaming relay and the internal UDP echo service.

The latter uses the existing legacy local relay mode. Local flow
instrumentation and console logging remain active, but managed file
logging and periodic metric output are not configured in this mode.

The UDP echo service does not exercise external UDP forwarding.
The integrated Windows benchmarks cover that forwarding path
independently of the real Hyper-V transport.

No external network destinations, enterprise servers, additional
network listeners on physical adapters, or policy exceptions are
required.

### Preparation

Build and deploy a clean, checksum-verified acceptance package
using the preceding deployment procedures.

Use the same published revision on the Windows host and Linux guest.

Ensure that:

- The guest forwarder service is initially inactive.
- No host connector process is running.
- Previous acceptance evidence is preserved.
- The guest has Python 3 available.
- Host and guest clocks are synchronized.
- Unrelated intensive workloads are stopped where practical.

### Native Windows Forwarding Benchmarks

Run the following command on Windows before starting the host
connector, from the extracted acceptance directory:

```powershell
& .\hyperv-connect-gateway.test.exe `
    '-test.run=^$' `
    '-test.bench=^BenchmarkForwarding' `
    '-test.benchmem' `
    '-test.benchtime=500ms' `
    '-test.count=5' `
    '-test.cpu=1,2' `
    '-test.timeout=15m' 2>&1 |
    Tee-Object -FilePath windows-forwarding.log

if ($LASTEXITCODE -ne 0) {
    throw "Native Windows forwarding benchmarks failed."
}
```

Do not run the race detector during performance measurements.

### Isolated Hyper-V Measurement

Use three terminals in the following order.

#### PowerShell A: Start the Host

Run from the extracted acceptance directory.

```powershell
& {
    $ErrorActionPreference = "Stop"

    if (
        Get-Process -Name "hyperv-connect-host" `
            -ErrorAction SilentlyContinue
    ) {
        throw "Host connector is already running."
    }

    foreach ($path in @(
        "host-performance.log",
        "host-performance.log.exit.json",
        "host-resources.jsonl"
    )) {
        if (Test-Path -LiteralPath $path) {
            throw "Performance evidence already exists."
        }
    }

    $vmName = Read-Host "Authorized Hyper-V VM name"
    $vm = Get-VM -Name $vmName

    if (@($vm).Count -ne 1 -or $vm.State -ne "Running") {
        throw "Expected one running authorized virtual machine."
    }

    $vmId = ([Guid]$vm.Id).ToString("D")

    $command = ".\hyperv-connect-host.exe -vm-id $vmId " +
        "-allow-tcp 192.168.127.1:9443 " +
        "-enable-local-relay-test > host-performance.log 2>&1"

    Write-Host "Starting isolated TCP relay host."

    & cmd.exe /d /c $command
}
```

Leave this terminal running.

#### PowerShell B: Start Resource Observation

Run from the same extracted acceptance directory.

```powershell
& .\watch-host-performance.ps1
```

Wait for the observer to report readiness.

The observer verifies the executable and isolated launch, retains
the native process handle, and records resource measurements
approximately once per second.

Do not interrupt the observer.

#### Linux Guest: Run Performance Measurements

Run from the extracted acceptance directory.

```bash
(
    set -euo pipefail

    if [[ -e guest-performance.jsonl ]]; then
        printf 'Performance evidence already exists.\n' >&2
        exit 1
    fi

    sudo systemctl start hyperv-connect.service

    if ! timeout 60s bash -c '
        until curl --noproxy "*" --fail --silent --max-time 2 \
            http://192.168.127.1:8080/ >/dev/null; do
            sleep 1
        done
    '; then
        printf 'Local gateway readiness timeout.\n' >&2
        exit 1
    fi

    python3 -B network-performance.py \
        --output guest-performance.jsonl
)
```

The script performs:

- An initial 15-second idle observation.
- Three repetitions of six TCP and UDP workloads.
- Twelve additional repeated load measurements.
- A final 15-second idle observation.

TCP sessions are deliberately short to remain within the existing
local relay session lifetime.

The workload uses one or four concurrent connections.
It verifies echoed payloads and records throughput, echo-operation
latency percentiles, UDP timeouts, and late responses.

Throughput is aggregate bidirectional successfully echoed application
payload goodput, not one-way transport line rate.

UDP timeout counts represent missing timely echo responses, not an
isolated measurement of transport packet loss.

### Controlled Shutdown and Evidence

After the guest performance script completes successfully:

1. Stop any optional live console log monitor.
2. Request controlled shutdown with Ctrl+C in PowerShell A.
3. Wait for PowerShell B to report the actual successful host exit.
4. Stop the guest forwarder service.

```bash
sudo systemctl stop hyperv-connect.service
systemctl is-active hyperv-connect.service || true
```

The expected guest service state is inactive.

Validate the closed Windows console log and independent exit report:

```powershell
& {
    $ErrorActionPreference = "Stop"

    . .\evidence.ps1

    Assert-HostExitEvidence `
        -Path ".\host-performance.log.exit.json" `
        -ConsoleLog ".\host-performance.log"

    $records = @(Read-HostEvidence -Path ".\host-performance.log")

    Assert-NoLifecycleFailures -Records $records

    $previous = -1
    $runtimeID = $null

    foreach ($message in @(
        "host.started"
        "vm.connected"
        "runtime.started"
        "runtime.transport.established"
        "host.shutdown.requested"
        "runtime.transport.ended"
        "runtime.stopping"
        "runtime.stopped"
        "runtime.cleanup.completed"
        "host.stopped"
    )) {
        $index = Get-EvidenceEventIndex `
            -Records $records `
            -Message $message

        if ($index -le $previous) {
            throw "Unexpected performance lifecycle order."
        }

        $record = $records[$index]

        if ($message -ceq "vm.connected") {
            $runtimeID = $record.'runtime.id'

            if ($null -eq $runtimeID) {
                throw "Missing performance runtime identity."
            }
        }

        if ($message -clike "runtime.*") {
            if ($record.'runtime.id' -ne $runtimeID) {
                throw "Unexpected performance runtime identity."
            }
        }

        if ($message -ceq "runtime.stopped") {
            if (
                -not (Test-EvidenceInteger $record.active_handlers) -or
                $record.active_handlers -ne 0
            ) {
                throw "Performance runtime retained active handlers."
            }
        }

        $previous = $index
    }

    if ($previous -ne ($records.Count - 1)) {
        throw "Unexpected events after host shutdown."
    }

    Write-Host "PASS: Native performance shutdown evidence"
}
```

Preserve the following local evidence:

- Windows forwarding benchmark output.
- Guest performance JSONL report.
- Host resource JSONL report.
- Host console log and hash-bound process exit report.
- Build provenance and relevant environment information.

The guest report contains workload timestamps for correlation with
the host resource samples. CPU utilization can be derived from
successive cumulative CPU-time and elapsed-time measurements.

Do not treat the short resource observation as proof of the absence
of long-term memory leaks. Report measurements and their limitations,
rather than inferring production performance guarantees.

If a measurement fails, preserve the partial evidence, request
controlled host shutdown, and stop the guest service. Use a fresh
evidence directory for a subsequent run.

## Test Reports

The acceptance scripts generate TAP version 13 reports.

| Report | Scope |
| --- | --- |
| `host-regression.tap` | Host environment and Windows regression |
| `guest-acceptance.tap` | Guest networking and external TCP |
| `recovery-acceptance.tap` | Interruption and recovery |
| `host-acceptance.tap` | Final runtime and lifecycle evidence |

Console evidence, managed file evidence, and the
hash-bound process exit report belong to the same
controlled native acceptance run.

A complete report includes a TAP plan and the recorded
test results.

An interrupted or incomplete report must not be interpreted
as a successful acceptance run.

## Exit Codes

The guest and recovery scripts use:

| Exit code | Meaning |
| --- | --- |
| 0 | All executed checks passed |
| 1 | At least one acceptance check failed |
| 2 | Invalid setup or reporting failure |

The host script returns zero for successful executed checks
and one for recorded acceptance failures.

Unexpected PowerShell execution errors must also be treated
as unsuccessful acceptance.

## Compatibility Evidence

Record the following for each new compatibility baseline:

- Source revision and working tree state.
- Go toolchain and dependency versions.
- Windows version and build.
- PowerShell version.
- Hyper-V environment information.
- Guest distribution and kernel.
- Guest forwarder build identity.
- Binary and script checksums.
- Applicable acceptance reports.
- Observed limitations and skipped checks.

See the [Compatibility Baseline](COMPATIBILITY.md) for the
previously validated environment.

## Coverage Limitations

The current acceptance suite does not automate every
historical experiment.

Additional acceptance coverage remains necessary for:

- Sustained concurrent TCP streaming.
- Automated external UDP acceptance and evidence correlation.
- QUIC and HTTP/3.
- IPv6 packet forwarding.
- Concurrent multi-VM operation.
- Guest and host operating system restart recovery.
- Network and VPN changes.
- Application-specific proxy authentication.
- Representative development workloads and Docker.

Component regression and a successful external HTTP request
do not establish general application compatibility.

## Evidence Handling

Keep private configurations, VM identifiers, external
test destinations, runtime logs, generated binaries, and
unsanitized acceptance reports outside version control.

Review all evidence before publishing compatibility results.

Only sanitized, environment-independent information belongs
in the public repository.

## Runtime Startup and Shutdown

The startup scripts provide a repeatable way to initialize
the host and guest networking environment.

They are intended for development and acceptance testing,
not production service management.

### Prerequisites

Windows host:

- Previously built host executable.
- Valid declarative network configuration.
- Authorized Hyper-V virtual machine.
- Authorized network destinations.
- PowerShell.

Linux guest:

- Guest forwarder with TAP persistence support.
- Administrative privileges for TAP configuration.
- Native dhcpcd service running.
- iproute2, curl, flock, and standard shell utilities.

Keep local configurations and runtime evidence outside
the public repository.

### Windows Host Startup

Place the following files in a dedicated local directory:

- `hyperv-connect-host.exe`
- `start-host.ps1`
- `watch-host-exit.ps1`
- `exit-evidence.ps1`
- `config.yaml`

Start the host connector:

```powershell
.\start-host.ps1
```

An alternative local configuration can be selected:

```powershell
.\start-host.ps1 -ConfigPath config.local.yaml
```

The script performs the following operations:

1. Verify the configuration and executable exist.
2. Check for an existing host connector process.
3. Record the executable SHA256.
4. Select a timestamped runtime log.
5. Start the host connector in the foreground.
6. Display the command for the independent exit observer.

Before controlled shutdown, execute the displayed observer
command in a separate PowerShell session and wait for READY.

The observer, rather than the startup script, records the
actual process exit code and console evidence hash.

The script explicitly enables external TCP and UDP forwarding.

Actual connectivity remains subject to the selected
network policy and underlying host network controls.

Optionally monitor the generated runtime log in a
separate PowerShell using the printed command.

Stop this optional monitor before host shutdown.
Keep the startup terminal and independent exit
observer available.

### Linux Guest Startup

Place the following files in a dedicated guest directory:

- `gvforwarder-nix`
- `start-guest.sh`

Ensure both files are executable:

```bash
chmod +x gvforwarder-nix start-guest.sh
```

Start the guest networking environment:

```bash
sudo ./start-guest.sh
```

The script performs the following operations:

1. Verify required commands and privileges.
2. Verify the native dhcpcd service is active.
3. Acquire an interface-specific startup lock.
4. Create or reuse a persistent TAP interface.
5. Configure the interface MAC address and MTU.
6. Start the forwarder using the preexisting TAP.
7. Wait for Ethernet carrier.
8. Request native DHCP configuration.
9. Wait for the expected IPv4 address and default route.
10. Validate the local gateway HTTP service.

Keep the startup terminal open.

The guest networking environment is ready when the script
reports `Guest Network Ready`.

### Default Guest Configuration

| Parameter | Default |
| --- | --- |
| TAP interface | tap0 |
| TAP MAC | 5a:94:ef:e4:0c:ee |
| MTU | 1500 |
| Guest IPv4 address | 192.168.127.2/24 |
| Gateway | 192.168.127.1 |
| Transport | vsock://2:1024/connect |
| Carrier timeout | 30 seconds |
| DHCP timeout | 30 seconds per readiness check |
| Shutdown timeout | 10 seconds before forced termination |

These defaults correspond to the controlled connectivity
experiment.

The startup script supports environment variable overrides
for compatible experimental configurations.

### Native DHCP Integration

The forwarder must use the `-preexisting` option when
the TAP interface is managed externally.

This avoids the forwarder's dependency on dhclient
for interface configuration.

The startup script requests configuration from the
existing dhcpcd service.

A successful DHCP control command does not indicate
that address assignment has completed.

DHCP processing and duplicate address detection may
continue asynchronously.

The script therefore waits for the expected address and
default route instead of using a fixed startup delay.

### Network Readiness

The guest startup script verifies:

- Ethernet carrier.
- Expected IPv4 address.
- Expected default route.
- Successful local gateway HTTP response.

These checks establish initial runtime readiness.

They do not replace the functional acceptance suite
or establish external application compatibility.

### Controlled Shutdown

Stop the Windows host connector first when collecting
host runtime shutdown evidence.

1. Start the independent exit observer.
2. Wait for the observer to report READY.
3. Stop any optional live log monitor.
4. Press Ctrl+C in the host startup terminal.
5. Wait for successful exit evidence from the observer.
6. Verify the closed runtime log contains all shutdown steps.
7. Verify the runtime reports zero active handlers.
8. Stop the guest startup script using Ctrl+C.

The guest startup script attempts to terminate its
forwarder process gracefully.

If the shutdown timeout is exceeded, the script
attempts forced process termination.

The persistent TAP interface is retained.

Persistent TAP retention does not imply that the
interface remains available after an operating
system reboot.

Do not delete the TAP interface while an active
forwarder is using it.

### Restart and Recovery

After stopping the existing runtime, execute the
host and guest startup scripts again.

The guest startup script can reuse an existing
persistent TAP interface without recreating it.

After a guest operating system reboot, the startup
script creates the TAP interface if it is absent.

The startup scripts do not provide continuous
service supervision or guaranteed automatic recovery
from every transport interruption.

Managed host and guest services remain separate
platform integration tasks.

### Troubleshooting

| Symptom | Action |
| --- | --- |
| Host executable missing | Verify local artifact directory |
| Host already running | Stop or reuse the existing runtime |
| Guest forwarder missing | Verify binary location and permissions |
| TAP already has carrier | Check for an existing forwarder |
| No Ethernet carrier | Inspect host and guest transport logs |
| DHCP timeout | Inspect the native dhcpcd service journal |
| Default route missing | Verify DHCP and guest network state |
| Gateway HTTP failure | Inspect the host runtime log |
| External connection rejected | Review the authorized network policy |

For DHCP diagnostics:

```bash
sudo journalctl -u dhcpcd.service -b -n 40 --no-pager
```

For guest network diagnostics:

```bash
ip -br addr
ip route
ip tuntap show
ip link show tap0
```

Investigate the failing startup stage before repeating
the complete initialization sequence.

Do not weaken existing network controls to resolve
connectivity failures.

## Project Transition Acceptance

The qualification of the canonical hyperv-connect project
structure is recorded in the
[project transition acceptance record](PROJECT-TRANSITION.md).
