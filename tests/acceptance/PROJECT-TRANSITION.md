# Project Transition Acceptance

## Qualification Baseline

- Date: 2026-12-17
- Branch: `feature/project-transition`
- Source commit: `793a527da97db2bd3ed1d5d19fd30cb82c545146`
- Source tree: `ed1898a8c1389ecae245a969e2172536c86db3c0`
- Source state: clean committed working tree
- Status: PASS for the defined native acceptance scope

This qualification validates the transition from the networking
research implementation to the canonical hyperv-connect project.

Historical qualification evidence remains available in the
[compatibility record](COMPATIBILITY.md) and
[application compatibility record](APPLICATION-COMPATIBILITY.md).

## Build Provenance

- Go: 1.26.12
- Nix: 2.36.0
- Build platform: Linux AMD64
- Target platform: Windows AMD64
- Acceptance archive: `hyperv-connect-acceptance-793a527.tar.gz`

Archive SHA256:

`e55d148e1ab5c79e2ca6ba0d1f4afbb8770ce4bb48b881bf896753ff2e19fd5b`

The canonical acceptance build completed successfully.
Archive and individual artifact integrity were verified on Windows.

### Windows Binary Integrity

| Artifact | SHA256 |
| --- | --- |
| `hyperv-connect-host.exe` | `03613b6b2ae54a1be4f709370bfd0542b685e75115dbc20cabf5512db2857b24` |
| `hyperv-connect-host.test.exe` | `3a244780e1feed2b05a5910fe5611e7131e0ceb01a27f6c590f28285ece33047` |
| `hyperv-connect-gateway.test.exe` | `a0f3a5d1d44d8d02376bacd563688520922b1e99ddb1f1ab7d6e95778050093c` |

## Engineering Qualification

All six canonical local quality gates passed before the
source commit was created.

The final local qualification completed in 195 seconds.

Linux and Windows static analysis reported zero findings.

Native and Windows vulnerability verification reported no
reachable vulnerabilities at qualification time.

Local Nix integration qualification passed.

## Native Environment

- Windows 11 Enterprise, AMD64
- OS version: 10.0.26200
- PowerShell: 5.1.26100.10248
- Hyper-V hypervisor present
- Hyper-V Virtual Machine Management running
- One authorized NixOS virtual machine
- No virtual switch attached to the guest network adapter
- Managed guest forwarder and persistent TAP integration
- Restricted declarative network policy

No Windows firewall or Hyper-V network configuration changes
were required during this qualification.

## Windows Regression

The native Windows host and gateway regression suites passed.

| Result | Count |
| --- | ---: |
| Passed | 7 |
| Failed | 0 |
| Skipped | 2 |

The skipped runtime evidence and lifecycle checks were
completed separately during native runtime acceptance.

## Managed Guest Integration

The managed guest service established the transport without
requiring a virtual machine restart.

| Check | Result |
| --- | --- |
| Managed guest service active | PASS |
| Persistent TAP interface active | PASS |
| DHCP address assignment | PASS |
| Default route through the virtual gateway | PASS |
| Local HTTP over TCP | PASS |
| Local UDP echo with a 33-byte payload | PASS |

## External TCP Acceptance

Three destinations were verified directly from Windows.

The restricted guest policy allowed two authorized TCP
destinations and rejected the unauthorized destination.

Host audit events confirmed the policy rejection.

Both admitted TCP connections completed successfully.

This qualification establishes native connection establishment
and policy enforcement. The external TCP probes did not
exchange application payloads.

## External UDP Acceptance

The primary and backup enterprise DNS destinations were
reachable directly from Windows.

The restricted guest policy allowed the primary destination
and rejected the backup destination.

Host audit evidence confirmed the rejected UDP flow.

Three DNS queries were sent using one guest UDP socket.

| Transfer | Datagrams | Bytes |
| --- | ---: | ---: |
| Outbound | 3 | 87 |
| Inbound | 3 | 360 |

All responses were validated against their transaction IDs.

The DNS response code was NXDOMAIN, which was valid for
the transport probe.

The completed UDP flow reported the expected idle timeout
outcome.

### UDP Tuple Recovery

After idle expiration, the same source address, source port,
destination address, and destination port were reused.

The recovered flow successfully exchanged another DNS query
and response.

Result: PASS.

## DNS Gateway Integration

A representative internal enterprise hostname was resolved
through the Windows native resolver.

The virtual gateway returned the matching IPv4 address
over both UDP and TCP DNS.

| Check | Result |
| --- | --- |
| Windows reference resolution | PASS |
| Gateway DNS over UDP | PASS |
| Gateway DNS over TCP | PASS |

Enterprise hostnames and destination addresses are intentionally
excluded from the published qualification evidence.

## Runtime Recovery

The managed guest service was stopped and started while the
Windows host process remained active.

The following behavior was observed:

- The local HTTP probe detected transport interruption.
- Runtime 1 terminated and completed cleanup.
- The same authorized virtual machine reconnected.
- Runtime 2 established the transport.
- The persistent TAP address and routing were restored.
- Both authorized external TCP destinations remained reachable.
- External UDP forwarding resumed successfully.

The observed recovery probe interval was 29 seconds,
including manual service operation.

This observation does not establish a guaranteed recovery
deadline or isolated implementation recovery latency.

## Controlled Host Shutdown

A new UDP flow was established before final process shutdown.

The periodic metrics snapshot reported one active UDP flow.

The host process was then stopped through its controlled
interrupt handling.

The active UDP flow completed with the cancelled outcome.

All runtime shutdown steps completed:

- Close transport.
- Stop internal services.
- Drain admitted handlers.
- Drain service workers.
- Destroy network stack.

Both authorized runtime instances completed cleanup.

The final shutdown snapshot reported no active TCP or UDP flows.

The host process terminated.

## Observability Qualification

Periodic metrics snapshots were emitted at the configured
10-second interval.

Both runtime instances emitted final shutdown snapshots.

### Aggregated UDP Flow Accounting

| Metric | Runtime 1 | Runtime 2 | Total |
| --- | ---: | ---: | ---: |
| Outbound datagrams | 4 | 2 | 6 |
| Inbound datagrams | 4 | 2 | 6 |
| Outbound bytes | 116 | 58 | 174 |
| Inbound bytes | 480 | 240 | 720 |
| Idle timeout outcomes | 2 | 1 | 3 |
| Cancelled outcomes | 0 | 1 | 1 |
| Final active UDP flows | 0 | 0 | 0 |

No suppressed audit events were reported.

The observed transfer statistics matched the controlled probes.

## Final Runtime Acceptance

| Result | Count |
| --- | ---: |
| Passed | 20 |
| Failed | 0 |
| Skipped | 6 |

The final runtime acceptance used both recovery and shutdown
requirements.

The six skipped checks were accounted for separately:

- Three binary integrity checks.
- Windows host regression.
- Windows gateway regression.
- Independently controlled TCP and UDP policy validation.

No required functional acceptance criterion remains unverified
within the defined native qualification scope.

## Outstanding Diagnostic Findings

Two existing diagnostic presentation discrepancies were
observed during qualification.

| Finding | Observation |
| --- | --- |
| PT-F01 | Startup output incorrectly reports external UDP forwarding as not integrated. |
| PT-F02 | TCP forwarding mode is rendered as a control character. |

### Owner Disposition

On 2026-12-17, the repository owner approved deferring PT-F01
and PT-F02 to the subsequent Observability Integration
milestone.

Both findings concern diagnostic presentation and do not
invalidate the qualified native networking behavior.

The subsequent milestone will also address unnecessary
third-party transport diagnostics and minimize identifying
information in emitted logs.

The findings remain open and must be addressed and qualified
within that milestone.

No production implementation changes are introduced by this
acceptance disposition.

The underlying TCP and UDP functional contracts passed
the native acceptance scope.

Transport termination also emits third-party diagnostic
messages during expected shutdown. Raw logs can contain
virtual machine and transport identifiers and must remain local.

## Acceptance Boundaries

This qualification covers the defined single-VM research
functionality after the structural project transition.

It does not establish:

- Concurrent multi-VM scalability.
- Production Windows service deployment.
- Guaranteed throughput or recovery latency.
- New enterprise DNS configuration capabilities.
- Developer Platform integration acceptance.
- General production readiness.

The existing application-level TCP payload compatibility
evidence remains historical.

## Acceptance Conclusion

The canonical project transition passed local engineering
qualification and native Windows and Hyper-V acceptance.

The qualified implementation revision is identified in the
qualification baseline.

The initial hosted CI run for the qualified implementation
revision passed all four applicable jobs.

Documentation deployment was expectedly skipped on the
pull request.

The repository owner approved the diagnostic finding
disposition.

The subsequent hosted CI run for acceptance documentation
revision `755056ad722d31a930cbd3e51ba52cfdec33af11` also passed
all four applicable jobs.

CodeRabbit skipped the automated review of pull request #3
because the project transition exceeded its supported
review file count.

On 2026-12-17, the repository owner approved accepting this
exception for the initial project transition pull request.

This decision does not establish that an automated review
was performed and does not waive repository protection,
final owner review, or merge authorization.

CodeRabbit remains enabled for subsequent development
pull requests.

Final documentation revision verification, owner review,
and merge authorization remain separate requirements.

Raw configuration, enterprise endpoint details, runtime
logs, TAP reports, and metric snapshots remain local.

## Merged Main Qualification

Pull request #3 was squash-merged on 2026-12-17 after
explicit owner authorization.

- Main commit: `2d11b4db14c85a89bb2b1d056088963088bc057e`
- Qualified tree: `e8dae2378439d3fa14b00e812a57d1a7235944d8`
- Main CI run: `50085724733`

The merged main tree matched the qualified pull request tree.

All five main CI jobs completed successfully:

- Canonical Quality Gate.
- Native Linux ARM64.
- Native Windows AMD64.
- Nix Integration Validation.
- GitHub Pages deployment.

All six published documentation navigation pages were
reachable. Mermaid diagrams rendered successfully.

The trusted main workflow populated the shared Nix store
cache with an initial cache size of 1.48 GiB.

The first cache lookup missed as expected for the new cache
key. Subsequent restoration remains to be verified.

The main branch ruleset was synchronized with all four
canonical required CI checks.

The project transition is complete.

No versioned software release is established by this
qualification.

### Main Qualification Evidence

- [Project transition pull request](https://github.com/DaniDeer/hyperv-connect/pull/3)
- [Qualified main CI run](https://github.com/DaniDeer/hyperv-connect/actions/runs/50085724733)
- [Published project documentation](https://danideer.github.io/hyperv-connect/)
