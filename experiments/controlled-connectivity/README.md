# Controlled Connectivity Experiment

## Objective

Evaluate policy-controlled networking between a Linux
guest and a Windows host using Hyper-V sockets and an
isolated gVisor network stack.

## Current implementation

- Authorized VM connection
- Ethernet transport over Hyper-V sockets
- Isolated gVisor networking
- Destination-based TCP allowlist
- Default-deny TCP policy
- Policy audit logging
- Internal HTTP, UDP and DNS services
- External forwarding disabled

## Manual validation

Date: 2026-12-03

| Test | Result |
| --- | --- |
| TCP policy: allowed destination (192.168.127.1:9443) | PASS |
| TCP policy: denied destination (192.168.127.1:9444) | PASS |
| Internal HTTP service (TCP 8080) | PASS |
| Internal UDP echo service (UDP 9000) | PASS |
| Internal DNS service (UDP 53) | PASS |
| Internal DNS service (TCP 53) | PASS |

All six manual tests passed.

The DNS tests returned valid NXDOMAIN responses.
External DNS resolution was not required or tested.

## Security boundaries

TCP policy decisions are currently validated in audit mode.
An ALLOW decision does not establish an external connection.

Actual external forwarding and runtime policy enforcement
have not been validated.

External forwarding remains disabled.

## Known limitations

- Guest TAP interface configuration is not persistent.
- Guest IP configuration must currently be restored manually
  when necessary.
- Actual policy-controlled external TCP forwarding is not
  validated.
- External DNS resolution is not validated.

## Guest test network

- Interface: hvconnect0
- Guest address: 192.168.127.2/24
- Virtual host address: 192.168.127.1
- MTU: 1500

No default route is required for the isolated tests.

## Stage 2: Isolated TCP policy enforcement

The TCP handler supports two operating modes:

- Audit mode (default): evaluate the policy and reject
  connection requests without creating a TCP endpoint.
- Local test mode: enforce the policy before creating
  a TCP endpoint and provide an isolated TCP echo service.

Local test mode requires explicit activation:

    -enable-local-test-forwarding

The local test data path is restricted to:

- 64 KiB maximum payload per connection
- 10-second connection deadline
- Explicitly permitted IPv4 address and TCP port
- Default-deny behavior for unconfigured destinations

No outgoing Windows network connections are established.
External forwarding remains disabled.

### Stage 2 validation

Date: 2026-12-03

| Test | Result |
| --- | --- |
| Audit mode: ALLOW with TCP reset | PASS |
| Local test mode: TCP connection establishment | PASS |
| Bidirectional TCP payload echo | PASS |
| Non-allowed destination: DENY with TCP reset | PASS |
| Empty allowlist: default-deny | PASS |
| Internal HTTP regression | PASS |
| Internal UDP echo regression | PASS |
| Internal DNS resolution over UDP | PASS |
| Internal DNS resolution over TCP | PASS |

All nine manual acceptance tests passed.

Automated policy tests passed with the Go race detector.
Windows AMD64 cross-compilation succeeded.
The transferred Windows binary was verified using SHA256.

### Remaining work

- Persistent guest TAP interface configuration
- Automated integration tests for the TCP data path
- Controlled host-side TCP relay in an authorized environment
- Runtime policy enforcement for outbound connections
- Connection lifecycle and resource management

External connectivity and corporate network integration
are outside the scope of this validation.

## Stage 3a: Session lifecycle and resource management

The TCP handler integrates an independent session manager
to bound resource consumption in the isolated local test
data path.

### Resource limits

| Resource | Limit |
| --- | --- |
| Pending TCP requests | 32 |
| Reserved test sessions | 8 |
| Session deadline | 10 seconds |
| Echo payload per connection | 64 KiB |

Policy evaluation occurs before session allocation.

Session slots are released after handler cleanup.
Release operations are idempotent and concurrency-safe.

### Automated validation

The session manager tests cover:

- Invalid configuration.
- Session capacity.
- Idempotent release.
- Session deadlines.
- Parent context cancellation.
- Canceled acquisitions.
- Concurrent release.

All policy and session manager tests passed with the
Go race detector enabled.

Windows AMD64 cross-compilation and SHA256 verification
of the transferred binary succeeded.

### Runtime validation

Date: 2026-12-03

| Test | Result |
| --- | --- |
| Basic TCP payload echo | PASS |
| Eight concurrent sessions | PASS |
| Ninth session rejection | PASS |
| Session slot reuse | PASS |
| Session timeout | PASS |
| Payload processing limit | PASS with limitation |
| Policy DENY regression | Host-side confirmed |
| Audit mode regression | PASS |
| HTTP, UDP and DNS regression | Host-side confirmed |

Guest-side responses for the DENY and internal service
regression tests were not captured in this checkpoint.

### Payload boundary observations

| Input bytes | Host echo bytes | Guest received bytes |
| --- | --- | --- |
| 32768 | 32768 | 32768 |
| 65536 | 65536 | 65536 |
| 131072 | 65536 | 24420 |

The echo processing limit is enforced.

Complete echo delivery was observed for payloads within
the configured limit. Excess input can result in incomplete
delivery when the connection is closed.

The precise TCP shutdown mechanism remains unverified.

### Remaining limitations

- Graceful TCP shutdown when input exceeds the payload limit.
- Cancellation during gVisor endpoint creation.
- VM disconnection propagation into session contexts.
- Explicit session termination reason logging.
- Automated integrated data-path tests.
- Persistent guest TAP configuration.

The session limits apply to the experimental TCP handler,
not to all internal network services.

No outgoing Windows network connections are established.
External forwarding remains disabled.

## Stage 3b: Bounded graceful TCP shutdown

The isolated TCP echo handler now supports TCP half-close
and bounded draining of excess incoming data.

The implementation uses a separate internal echo package
and preserves the existing session manager and TCP policy.

### Shutdown behavior

- Maximum echoed payload: 64 KiB.
- Maximum additional discarded input: 64 KiB.
- Shutdown grace period: two seconds.
- Overall session deadline: ten seconds.
- Maximum reserved sessions: eight.

The shutdown grace period cannot extend the overall
session deadline.

These limits are experimental settings and do not
represent production networking requirements.

### Automated validation

- Native TCP half-close.
- Byte-exact payload integrity.
- Payload below, at, and above the echo limit.
- Existing policy and session manager regression tests.
- All internal packages passed with the Go race detector.
- Windows AMD64 build and SHA256 verification succeeded.

### Runtime validation

Date: 2026-12-03

| Input bytes | Previous receive count | New receive count |
| --- | --- | --- |
| 32768 | 32768 | 32768 |
| 65536 | 65536 | 65536 |
| 131072 | 24420 | 65536 |

All three payload boundary tests passed.

Additional runtime regression tests:

- Eight concurrent sessions: PASS.
- Ninth session rejection: PASS.
- Session timeout: PASS.
- Session slot reuse: PASS.
- TCP policy DENY: PASS.
- HTTP: PASS.
- UDP: PASS.
- DNS over UDP: PASS.
- DNS over TCP: PASS.

Both host-side and guest-side results were captured.

### Remaining limitations

Clients that do not half-close their sending direction
may reach the session deadline despite successful
payload transfer.

Complete echo delivery is not guaranteed for arbitrary
input exceeding the bounded drain limit.

Endpoint creation cancellation, VM disconnection
propagation, and termination reason logging remain open.

No host-side relay has been implemented.
External forwarding remains disabled.

## Stage 3c: Native TCP transport evaluation

Date: 2026-12-03

Native TCP transport primitives were evaluated using
isolated loopback connections in Codespaces.

### Validated capabilities

- TCP half-close and subsequent response delivery.
- Read termination following context cancellation.
- Write termination following context cancellation.
- Concurrent bidirectional TCP data transfer.
- Byte-exact delivery of 1 MiB in each direction.
- Existing echo, policy, and session regression tests.
- Successful execution with the Go race detector.

### Evaluation boundaries

The tests use native TCP loopback connections only.

Cancellation tests do not deterministically establish
that an operation was blocked before cancellation.

The bidirectional transfer test validates native TCP
behavior, not a relay between independent connections.

Host-side relay integration remains pending.
External forwarding remains disabled.

### Integrated transport lifecycle

Validated on 2026-12-03.

- Two independent native TCP connection pairs.
- Four concurrent transfer directions.
- Byte-exact delivery of 1 MiB per direction.
- Connection cleanup following session timeout.
- Explicit session release after connection closure.
- Successful session capacity recovery.
- All internal tests passed with the Go race detector.

The connection pairs were operated independently.
An integrated relay data path has not yet been validated.

External forwarding remains disabled.

### Loopback relay data path and incremental processing

Validated on 2026-12-03.

Buffered relay data path:

- Two connected native TCP connection pairs.
- Byte-exact delivery of a 1 MiB request.
- Byte-exact delivery of a 1 MiB response.
- Successful TCP half-close propagation.

Incremental TCP processing:

- Successful processing of an 8 MiB data stream.
- Fixed 32 KiB application-level processing buffer.
- Processing started before the sender completed.
- SHA256 payload integrity verified.

All internal regression tests passed with the Go race
detector enabled.

The relay test uses bounded, fully buffered messages.
The incremental processing test uses a single native
TCP connection and does not measure total process memory.

Integrated full-duplex relay streaming and cancellation
remain unvalidated.

External forwarding remains disabled.
