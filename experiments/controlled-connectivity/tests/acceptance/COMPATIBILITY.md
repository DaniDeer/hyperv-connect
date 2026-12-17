# Compatibility Baseline

## Baseline Status

- Validation date: 2026-12-05
- Experiment: Controlled Connectivity
- Branch: `research/networking-evaluation`
- Source checkpoint: `0372e8be7e0f59c1474083d590c55ecdc96b7086`
- Source state: modified working tree
- Acceptance status: PASS for the tested scope

This baseline records an experimentally validated combination of operating systems, runtime dependencies, and networking components.

It does not represent a general compatibility guarantee for other versions or environments.

## Validated Environment

| Component | Version |
| --- | --- |
| Host operating system | Windows 11 Enterprise |
| Windows version | 10.0.26200 |
| Windows build | 26200 |
| Windows architecture | amd64 |
| PowerShell | 5.1.26100.9818 |
| Hyper-V | Windows integrated hypervisor |
| Guest operating system | NixOS 26.05 (Yarara) |
| NixOS build | 26.05.20261122.0dc498b |
| Linux kernel | 6.18.64 |
| Guest architecture | x86_64 |
| Go toolchain | 1.26.10 |
| Build platform | Linux/amd64 |
| Target platform | Windows/amd64 |
| CGO | Disabled |

The exact Hyper-V component version and guest forwarder build identity require additional metadata.

## Validated Dependencies

| Dependency | Version |
| --- | --- |
| `github.com/Microsoft/go-winio` | v0.6.4 |
| `github.com/containers/gvisor-tap-vsock` | v0.9.1 |
| `gvisor.dev/gvisor` | v0.0.0-20260413194555-9680d69bf798 |
| `github.com/miekg/dns` | v1.1.73 |
| `go.yaml.in/yaml/v3` | v3.0.5 |
| `github.com/google/gopacket` | v1.1.19 |
| `github.com/google/btree` | v1.1.2 |
| `github.com/insomniacslk/dhcp` | v0.0.0-20240710054256-ddd8a41251c9 |

The complete module dependency graph and embedded executable build information are captured in the local `build-info.txt` artifact.

## Acceptance Results

| Test area | Result |
| --- | --- |
| Internal Go regression | PASS — 9 packages |
| Linux race detector | PASS |
| Windows cross-compilation | PASS |
| Windows integration suite | PASS |
| Artifact integrity | PASS |
| Host regression report | 5 passed, 0 failed, 2 skipped |
| Guest acceptance report | 12 passed, 0 failed, 0 skipped |
| Transport recovery report | 3 passed, 0 failed, 0 skipped |
| Host shutdown report | 21 passed, 0 failed, 3 skipped |

Skipped checks were intentional because the corresponding functionality was validated during separate acceptance phases.

## Validated Capabilities

- Declarative VM-to-policy assignments.
- Rejection of an unauthorized zero-value VM identifier.
- Hyper-V socket transport.
- Ethernet frame transport.
- Persistent guest TAP interface reuse.
- IPv4 gateway initialization.
- Guest IPv4 address, gateway, and resolver configuration.
- Local HTTP gateway service.
- Local DNS resolution over UDP and TCP.
- Native host IPv4 name resolution.
- DNS resolution through the guest system resolver.
- External TCP forwarding to an explicitly authorized destination.
- TCP destination policy enforcement.
- Bidirectional TCP relay.
- Extended TCP sessions in component integration tests.
- Runtime cleanup after guest transport interruption.
- Transport recovery within the same host process.
- Controlled host process shutdown.
- Complete runtime resource cleanup with zero remaining active handlers.

## Transport Recovery

The observed recovery interval was 21 seconds.

This interval includes manual interruption and restart of the guest forwarder. It is not a measurement of automatic reconnection latency or a performance guarantee.

The host successfully destroyed the previous network runtime and initialized a new isolated runtime without restarting the host process.

## Controlled Shutdown

All five runtime shutdown steps completed successfully:

1. Close transport.
2. Stop internal services.
3. Drain admitted handlers.
4. Drain service workers.
5. Destroy network stack.

The final runtime reported zero active handlers and the host process reported successful termination.

## Validated Binary Identity

| Artifact | SHA256 |
| --- | --- |
| `controlled-connectivity-host.exe` | `96d4ec103aeeebe881c1240aebf13559790e977511dcf98774cb4ea53af3df50` |
| `controlled-connectivity-host.test.exe` | `0d7ff2c09033261371b0530166a7d8a473a9f07d9f219ac031de7d99699d3d81` |

These hashes identify the binaries used during this acceptance
run. They are not expected to remain unchanged after source
or dependency updates.

The binaries were built from a modified working tree.
The source checkpoint alone is therefore insufficient
to reproduce these exact artifacts.

## Acceptance Tooling Corrections

The initial acceptance execution identified three issues
in the test tooling:

- An invalid trailing comma in the PowerShell parameter
  declaration.
- DNS output parsing that did not account for lines
  containing fewer than four fields.
- A negative TCP test that depended on a specific curl
  error message.

The corrected scripts were successfully executed.

An additional logging issue was observed when using a
Windows PowerShell pipeline with `Tee-Object`.

The pipeline did not retain all shutdown messages.

Direct stdout and stderr redirection through `cmd.exe`
successfully captured the complete shutdown sequence.

No Go runtime changes were required to resolve these
acceptance tooling issues.

## Known Limitations

- External UDP forwarding is not integrated.
- IPv6 packet forwarding is not implemented.
- Native DNS resolution is limited to address lookups.
- Positive AAAA resolution has been tested with an injected
  resolver, but not against a real host DNS endpoint.
- DNS responses use synthesized TTL values.
- Native resolver errors do not reliably distinguish
  NXDOMAIN from NODATA.
- Full guest operating system reboot recovery has not
  been validated by this acceptance run.
- Simultaneous multi-VM runtime operation is not implemented.
- Application-specific proxy acceptance remains outstanding.
- The GitHub Actions regression workflow had not yet
  been executed at the time of this original acceptance.
  The subsequent successful execution is recorded in
  the final security-patched baseline.
- Physical Hyper-V acceptance requires a separately
  configured test environment.

## Regression Policy

Re-run the automated regression suite and the applicable
Hyper-V acceptance checks whenever a relevant runtime
dependency, host operating system component, guest kernel,
or guest forwarder changes.

A successful CI run does not replace physical Hyper-V
acceptance.

## Evidence Handling

Runtime logs, local configuration files, test destinations,
VM identifiers, and machine-readable acceptance reports
must remain local unless explicitly sanitized for publication.

Only environment-independent compatibility information
and sanitized acceptance results belong in the public
repository.

## Final Security-Patched Baseline

### Validation Status

- Date: 2026-12-05
- Status: PASS for the tested scope
- Go version: 1.26.11
- Target: Windows amd64
- CGO: disabled

This supplementary baseline validates the final
security-patched build of the controlled connectivity
experiment.

The original compatibility baseline remains historical
acceptance evidence and is not superseded retroactively.

### Changes Since the Original Baseline

- Explicit and implicit YAML null values are rejected.
- Configuration validation regression tests were added.
- Go was updated from 1.26.10 to 1.26.11.
- A separate pinned Nixpkgs input provides the patched
  Go toolchain.
- CI actions were pinned to immutable commit hashes.
- Acceptance script syntax checks were added.
- Gateway integration test names were clarified.
- Local configuration and evidence exclusions were
  extended.

Existing networking dependencies and forwarding
mechanisms remain unchanged.

### Final Acceptance Results

| Validation | Passed | Failed | Skipped |
| --- | ---: | ---: | ---: |
| Host regression checks | 5 | 0 | 2 |
| Guest acceptance checks | 12 | 0 | 0 |
| Host runtime checks | 25 | 0 | 1 |
| Total | 42 | 0 | 3 |

The Windows regression suite passed all 22 top-level
test functions.

All nine internal Go packages passed regression testing
with race detection enabled.

The acceptance check totals include repeated environment
and binary integrity checks.

Skipped checks were intentional because regression,
runtime, and lifecycle evidence were collected in
separate acceptance steps.

### Final Runtime Validation

The final build successfully demonstrated:

- Declarative configuration loading.
- Authorized Hyper-V VM connection.
- Ethernet transport establishment.
- Generic IPv4 gateway operation.
- Automatic IPv4 configuration through DHCP.
- Local HTTP connectivity.
- Local DNS over UDP and TCP.
- Native host address resolution.
- Authorized external TCP connectivity.
- Rejection of an unauthorized TCP destination.
- Successful bidirectional TCP relay.
- Controlled shutdown of an active VM transport.
- Completion of all five runtime shutdown steps.
- Zero remaining active handlers.

No runtime lifecycle failures were recorded.

Transport recovery was not repeated for this build.
The original recovery acceptance remains historical
evidence.

The reported scope does not imply general production
readiness or compatibility with untested environments.

### Security Assessment

The Go standard library vulnerability GO-2026-6859
was reported for the original Go 1.26.10 build.

The finding was resolved by updating the build toolchain
to Go 1.26.11.

The final vulnerability scan used govulncheck 1.3.0
and a vulnerability database updated on 2026-12-04.

| Assessment level | Findings |
| --- | ---: |
| Reachable vulnerable symbols | 0 |
| Imported vulnerable packages | 0 |
| Module-level vulnerabilities | 1 |

The remaining module-level finding is GO-2026-6237
in github.com/insomniacslk/dhcp.

Affected dependency version:

`v0.0.0-20240710054256-ddd8a41251c9`

Reported fixed version:

`v0.0.0-20260719225207-c76316d4aa82`

No reachable vulnerable call path was identified
by the scanner.

The dependency update is deferred and remains an open
maintenance item.

These results describe the scanner findings at the time
of validation and do not guarantee the absence of
security vulnerabilities.

### Final Binary Identity

| Artifact | SHA256 |
| --- | --- |
| `controlled-connectivity-host.exe` | `56fd899c59cda166c16fd94f9c0388fb53dbfad23ff80fcde3b52f534dec1a59` |
| `controlled-connectivity-host.test.exe` | `a8dff5a84e97d55dae6541af026f423e757f38adf6e437212808707dd4f73d05` |

Source checkpoint:

`0372e8be7e0f59c1474083d590c55ecdc96b7086`

Both binaries were built from a modified working tree.

The source checkpoint alone is insufficient to reproduce
the exact accepted artifacts.

### Final Quality Gates

- Go module integrity: PASS
- Go formatting: PASS
- Internal regression with race detection: PASS
- Linux static analysis: PASS
- Windows static analysis: PASS
- Bash acceptance script syntax: PASS
- GitHub Actions workflow validation: PASS
- Markdown lint: PASS
- Documentation link validation: PASS
- Strict documentation build: PASS
- Repository whitespace validation: PASS
- Windows cross-compilation: PASS
- Windows binary integrity: PASS
- Windows regression: PASS
- Real Hyper-V guest acceptance: PASS
- Host runtime acceptance: PASS
- Controlled shutdown: PASS

### GitHub Actions Validation

The first GitHub-hosted regression workflow completed
successfully on 2026-12-05.

| Property | Value |
| --- | --- |
| Workflow | Controlled Connectivity |
| Event | Push |
| Branch | research/networking-evaluation |
| Commit | b23869743671befc26b5a06346d6022b22b364b3 |
| Run ID | 47532261785 |
| Duration | 2 minutes and 3 seconds |
| Overall result | PASS |
| Linux regression | PASS |
| Windows regression | PASS |

[GitHub Actions run](https://github.com/DaniDeer/hyperv-connect/actions/runs/47532261785)

This workflow validates the committed Stage 8 source
on GitHub-hosted runners.

The physical Hyper-V acceptance was performed with
the locally built artifacts identified above.

The successful workflow does not imply identical binary
hashes or replace physical Hyper-V acceptance.

Stage 8 is complete for its defined experimental scope.
Outstanding application compatibility, operational,
networking, and dependency maintenance tasks remain
tracked in the project roadmap.

## Runtime Startup Script Acceptance

### Validation Status

- Date: 2026-12-06
- Milestone: Stage 9.0
- Status: PASS for the tested scope
- Host implementation: unchanged Stage 8 baseline
- Go version: 1.26.11

Reusable startup scripts were introduced to eliminate
repeated manual runtime initialization.

No changes to the host networking implementation or
guest forwarder were required.

### Guest Forwarder Identity

- Artifact: `gvforwarder-nix`
- Build: Nix-built guest forwarder with TAP persistence patch

SHA256:

`0770e3d117e8436617556a95193434e27958b8cd3fab18cb8297a3bea4c42235`

### Acceptance Results

| ID | Validation | Result |
| --- | --- | --- |
| START-01 | Host startup | PASS |
| START-02 | Timestamped runtime log | PASS |
| START-03 | Duplicate host prevention | PASS |
| START-04 | Persistent TAP reuse | PASS |
| START-05 | Guest forwarder startup | PASS |
| START-06 | DHCP address and default route | PASS |
| START-07 | Gateway HTTP readiness | PASS |
| START-08 | Duplicate guest prevention | PASS |
| START-09 | Controlled host shutdown in listener state | PASS |
| START-10 | Guest process cleanup | PASS |
| START-11 | Persistent TAP retention | PASS |
| START-12 | Scripted runtime restart | PASS |

All twelve acceptance checks passed within the defined
validation scope.

### Native DHCP Integration

The guest uses the existing NixOS dhcpcd service instead
of the forwarder's built-in dhclient invocation.

The persistent TAP interface is prepared before starting
the forwarder with the preexisting interface option.

The DHCP control command returns before address assignment
and duplicate address detection necessarily complete.

The startup script therefore verifies actual network
readiness rather than relying on a fixed delay.

The observed missing `/etc/dhcpcd.conf` warning did not
prevent successful configuration through the running
NixOS DHCP service.

### Lifecycle Validation

Duplicate host and guest startup attempts were rejected
without interrupting the existing network runtime.

Guest shutdown terminated the forwarder without requiring
forced process termination.

All five host runtime cleanup steps completed successfully
after guest transport disconnection.

Zero active handlers remained.

The host startup wrapper successfully propagated controlled
process cancellation while the host was waiting for an
authorized VM connection.

Both startup scripts subsequently restored the networking
environment without additional manual TAP or DHCP commands.

### Remaining Limitations

- Controlled host wrapper shutdown during an active VM
  connection has not been separately validated.
- Fully scripted startup immediately after an operating
  system reboot remains unvalidated.
- Continuous service supervision is not implemented.
- Automatic recovery from operating system restarts
  remains outside the tested scope.
- Timeout and forced termination paths have not been
  practically exercised.
- Application compatibility requires separate acceptance.

The startup scripts are experimental development and
acceptance tooling, not production service managers.

The established Stage 8 networking compatibility baseline
remains unchanged.

## Native UDP Research Checkpoint

### Validation Status

- Date: 2026-12-17
- Branch: `research/networking-evaluation`
- Source checkpoint:
  `58819adf77e0ac66d709ba3a0e9367927fb4a705`
- Source state: clean committed working tree
- Status: PASS for the defined native functional acceptance scope

This checkpoint validates the refactored gateway runtime,
external UDP forwarding, TCP regression, protocol-specific
network policies, and local observability.

It establishes the functional reference for the subsequent
project transition.

Historical compatibility records remain unchanged.

### Validation Environment

| Component | Value |
| --- | --- |
| Host operating system | Windows 11 Enterprise |
| Windows build | 26200 |
| PowerShell | 5.1.26100.10248 |
| Host architecture | amd64 |
| Go toolchain | 1.26.11 |
| Build platform | Linux/amd64 |
| Target platform | Windows/amd64 |
| CGO | Disabled |
| Guest operating system | NixOS |
| Guest networking | Managed persistent TAP and Hyper-V socket |

The exact guest kernel and forwarder artifact identity
were not independently reacquired during this run.

### Automated Qualification

| Validation | Result |
| --- | --- |
| Module integrity | PASS |
| Linux static analysis | PASS |
| Linux race-enabled tests | PASS |
| Windows host cross-build | PASS |
| Windows test binary builds | PASS |
| Acceptance artifact integrity | PASS |
| Native Windows host regression | PASS |
| Native Windows gateway integration | PASS |

All 139 previously recorded unique test function names
remain present. The checkpoint contains 254 unique test
function names, including 115 additional names.

Test function name preservation is not an independent
proof of equivalent behavioral test coverage.

### Native Functional Acceptance

| Validation | Result |
| --- | --- |
| Authorized VM connection | PASS |
| Guest forwarder reconnection | PASS |
| Local TCP gateway connectivity | PASS |
| Local UDP echo and payload integrity | PASS |
| External UDP DNS request and response delivery | PASS |
| UDP destination policy enforcement | PASS |
| UDP session reuse | PASS |
| UDP idle expiration | PASS |
| UDP tuple reuse after expiration | PASS |
| Authorized external TCP connections | PASS |
| TCP destination policy enforcement | PASS |
| Controlled runtime shutdown | PASS |
| Final diagnostic metric snapshot | PASS |

External UDP acceptance used authorized DNS endpoints.
Native host reference tests established their reachability
before connector policy tests were executed.

This validation does not establish unrestricted application
compatibility or arbitrary external UDP payload support.

The native TCP regression verified connection establishment
and policy enforcement. Extended TCP data transfer was
qualified separately by native Windows integration tests.

### UDP Lifecycle Evidence

The initial authorized flow delivered three DNS requests
and received three valid responses using one transport.

The denied UDP flow was rejected by the connector policy.

The initial authorized flow expired automatically:

- Flow lifetime: 61.0546643 seconds.
- Sent datagrams: 3.
- Sent bytes: 87.
- Received datagrams: 3.
- Received bytes: 360.
- Completion outcome: `idle_timeout`.
- Remaining active UDP flows: 0.

The original UDP tuple was subsequently reused successfully
without restarting the host or gateway runtime.

The observed flow lifetime is an individual acceptance
measurement, not a timing or performance guarantee.

### Final Runtime Accounting

| Metric | TCP | UDP |
| --- | ---: | ---: |
| Flow requests | 6 | 3 |
| Policy rejections | 2 | 1 |
| Transport creations | 4 | 2 |
| Completed flows | 4 | 2 |
| Active flows | 0 | 0 |
| Suppressed audit events | 0 | 0 |

Final UDP accounting:

- Sent datagrams: 4.
- Sent bytes: 116.
- Received datagrams: 4.
- Received bytes: 480.

Both UDP flows completed with the `idle_timeout` outcome.
All four admitted TCP flows completed successfully.

### Controlled Shutdown

All five runtime shutdown steps completed successfully:

1. Close transport.
2. Stop internal services.
3. Drain admitted handlers.
4. Drain service workers.
5. Destroy network stack.

The final metric snapshot was emitted with the `shutdown`
trigger and reported zero active TCP and UDP flows.

The runtime reported zero remaining active handlers.
Runtime cleanup and normal host process termination were
recorded in the runtime log.

The numeric process exit code was not independently
recorded.

### Acceptance Artifact Identity

Acceptance archive:

`acceptance-58819ad.tar.gz`

SHA256:

`84b5daef98669efe479e0d6bb5a6de9fd6c465c347d4c7428147b814c788dbeb`

The local archive contains separate Windows host and gateway
test executables, build metadata, acceptance tooling, and
an artifact checksum manifest.

Archive and individual artifact integrity were verified
before native Windows execution.

### Known Findings and Remaining Scope

- The startup message incorrectly reports that external UDP
  forwarding is not integrated.
- TCP audit output renders the numeric forwarding mode
  as a control character rather than a descriptive string.
- Existing acceptance tooling still expects historical
  text-based TCP policy messages.
- Productive go-logx integration remains outstanding.
- Release-specific security qualification remains outstanding.
- Broader application compatibility and production operational
  qualification remain outstanding.

These items will be addressed through the regular project
development and qualification workflow.

This checkpoint does not constitute a release authorization
or a general production readiness assessment.

Private configurations, destination addresses, VM identities,
runtime logs, and unsanitized test evidence remain local.
