# Controlled Connectivity Experiment

## Objective

Evaluate policy-controlled networking between a Linux
guest and a Windows host using Hyper-V sockets and an
isolated gVisor network stack.

## Current implementation

- Authorized VM connection
- Rejection of unauthorized VM identities
- Automatic transport reconnection
- TAP persistence with patched gvforwarder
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

TCP policy decisions are validated in audit mode and
isolated local TCP test mode.

An ALLOW decision does not establish an external connection.

External forwarding and enforcement of host or organizational
network policies have not been validated.

External forwarding remains disabled.

## Known limitations

- The original gvforwarder clears TAP persistence.
  This is resolved by the patched connector described in Stage 4b.
- Declarative guest network configuration across operating
  system restarts remains unvalidated.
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

## Stage 4a: Negative VM authorization

Date: 2026-12-03

| Test | Result |
| --- | --- |
| Unauthorized VM identity rejection | PASS |
| Five unauthorized connection attempts rejected | PASS |
| Authorized VM reconnection | PASS |
| Ethernet transport recovery | PASS |
| Internal HTTP connectivity | PASS |

The host was configured with a different allowed VM identity
to validate rejection of the connecting guest.

Restoring the correct authorized identity restored
connectivity.

Concurrent multi-VM isolation was not evaluated.

## Stage 4b: Automatic reconnection and TAP persistence

Date: 2026-12-03

### Root cause

The original gvforwarder v0.9.1 clears the TAP persistence
flag when opening an existing interface.

The water dependency explicitly applies TUNSETPERSIST.
Without the Persist option, closing the TAP descriptor
can remove the interface and its network configuration.

The existing `-preexisting` option skips interface
configuration but does not preserve TAP persistence.

### Upstream patch

An optional `-persist` flag passes the requested persistence
setting to the underlying TAP implementation.

The default remains false for backward compatibility.

The patch is maintained under `patches/gvisor-tap-vsock/`
pending upstream acceptance.

The fix has been submitted upstream in
[pull request #799](https://github.com/containers/gvisor-tap-vsock/pull/799),
addressing
[issue #798](https://github.com/containers/gvisor-tap-vsock/issues/798).

### Nix package

Build the patched connector from the repository root:

    nix build .#gvforwarder --no-update-lock-file

The package uses hash-pinned gvisor-tap-vsock v0.9.1 sources
and the dependencies included in the upstream vendor directory.

The patch is applied automatically during the build.

### Guest configuration

The isolated test environment uses a preconfigured persistent
TAP interface.

    sudo ip tuntap add dev hvconnect0 mode tap
    sudo ip link set dev hvconnect0 address 5a:94:ef:e4:0c:ee
    sudo ip addr replace 192.168.127.2/24 dev hvconnect0
    sudo ip link set dev hvconnect0 up

Start the patched connector:

    sudo ./gvforwarder \
        -iface=hvconnect0 \
        -preexisting \
        -persist \
        -stop-if-exist="" \
        -mtu=1500

No default route is required for this isolated experiment.

### Runtime acceptance

| Recovery property | Original | Patched | Nix build |
| --- | --- | --- | --- |
| Initial HTTP connectivity | PASS | PASS | PASS |
| Automatic transport reconnection | PASS | PASS | PASS |
| TAP persistence retained | FAIL | PASS | PASS |
| IPv4 configuration retained | FAIL | PASS | PASS |
| HTTP restored automatically | FAIL | PASS | PASS |
| Manual network recovery required | Yes | No | No |

During the host process interruption, the patched TAP
interface retained its persistence flag and IPv4 address.

After the host process restarted, the connector restored
the Ethernet transport and internal HTTP connectivity
without guest-side intervention.

Both the manually built and Nix-built patched connectors
passed runtime validation.

### Remaining limitations

- Declarative TAP and service configuration across guest reboots.
- Host operating system restart recovery.
- Network and VPN change recovery.
- Production service lifecycle integration.
- Multi-VM isolation.

External forwarding remains disabled.

## Stage 5: Integrated bidirectional TCP streaming relay

Date: 2026-12-03

### Implementation

The reusable streaming relay has been integrated into the
existing gVisor TCP data path.

The experiment supports three mutually exclusive operation modes:

- Policy evaluation without forwarding (default).
- Bounded local gVisor echo test.
- Integrated local TCP streaming relay test.

The streaming relay uses a shared connection interface
supporting native TCP connections and gVisor TCP connections.

### Data path

    Linux application
        |
    Linux TAP interface
        |
    Hyper-V socket transport
        |
    gVisor TCP endpoint
        |
    Destination policy
        |
    Session manager
        |
    Bidirectional streaming relay
        |
    Dedicated native TCP loopback test service

### Implementation properties

- Concurrent bidirectional stream processing.
- Fixed 32 KiB copy buffer per transfer direction.
- 64 KiB total explicit relay copy buffers per session.
- TCP half-close propagation.
- Context-based cancellation.
- Connection cleanup before session release.
- Maximum of eight active sessions.
- Ten-second session deadline.
- Existing bounded echo mode retained.
- Default-deny destination policy retained.

The local relay test is restricted to the virtual destination
`192.168.127.1:9443`.

The native test service is created by the host process and
binds exclusively to an automatically allocated IPv4 loopback port.

No guest-provided address is used as a native connection target.

### Host configuration

Build the Windows host binary from the experiment directory:

    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
        go build -trimpath \
        -o dist/controlled-connectivity-relay-host.exe \
        ./cmd/host

Start the host in local relay test mode:

    .\controlled-connectivity-relay-host.exe `
        -vm-id $vmId `
        -allow-tcp "192.168.127.1:9443" `
        -enable-local-relay-test

The bounded echo mode and local relay mode cannot be enabled
simultaneously.

### Guest configuration

The existing persistent TAP interface and patched gvforwarder
configuration from Stage 4b remain unchanged.

No additional guest network configuration is required.

Test the integrated TCP data path:

    printf 'hyperv-connect-relay-test\n' |
        nc -N -w 5 192.168.127.1 9443

### Automated validation

The native loopback acceptance tests verified:

- Simultaneous bidirectional transfers of 8 MiB per direction.
- Incremental delivery before sender completion.
- SHA256 payload integrity.
- TCP half-close propagation.
- Context cancellation.
- Connection cleanup.
- Session capacity recovery.

All internal package tests passed with the Go race detector:

    go test -race ./internal/...

The Windows AMD64 host build completed successfully.

### Runtime acceptance

The integrated data path was validated using a NixOS Linux AMD64
guest and a Windows Hyper-V host.

| Test | Result |
| --- | --- |
| Initial TCP transfer | PASS |
| 32 KiB payload integrity | PASS |
| 64 KiB payload integrity | PASS |
| 128 KiB payload integrity | PASS |
| 1 MiB payload integrity | PASS |
| 8 MiB payload integrity | PASS |
| Default-deny policy | PASS |
| HTTP service regression | PASS |
| UDP service regression | PASS |
| DNS over UDP regression | PASS |
| DNS over TCP regression | PASS |
| Relay session recovery | PASS |

All twelve runtime acceptance tests passed.

### Payload validation

| Payload | Guest to target (bytes) | Target to guest (bytes) | Integrity |
| --- | --- | --- | --- |
| 32 KiB | 32768 | 32768 | PASS |
| 64 KiB | 65536 | 65536 | PASS |
| 128 KiB | 131072 | 131072 | PASS |
| 1 MiB | 1048576 | 1048576 | PASS |
| 8 MiB | 8388608 | 8388608 | PASS |

All tested payloads were returned byte-for-byte identical.

SHA256 hashes and host-side transfer counters matched for
every payload size.

All five payload validation sessions terminated without errors.

The integrated streaming relay successfully transferred a
payload 128 times larger than the previous bounded echo limit
of 64 KiB.

The existing ten-second session deadline was retained.

The largest validated payload of 8 MiB represents the tested
transfer size, not an implementation limit.

### Transport recovery

Automatic guest transport reconnection was confirmed when
starting the new host binary.

The running guest connector re-established the Ethernet
transport without requiring a restart or manual network
reconfiguration.

Sequential relay sessions completed successfully without
observed session capacity leakage.

The rejection of a disallowed TCP destination did not affect
subsequent authorized relay sessions.

### Validated host binary

- Platform: Windows AMD64.
- Binary: `controlled-connectivity-relay-host.exe`.
- SHA256:
  `e21dcba19ee3520403dd584d3cb269fd05e07e0bb26daadb30edb5a772ac41c5`

The SHA256 hash was verified after transferring the binary
to the Windows host.

### Remaining limitations

- Concurrent integrated relay sessions under load.
- Cancellation during blocked writes.
- Explicit deadline and transfer failure validation.
- Immediate session cancellation on VM transport disconnection.
- Sustained throughput and resource consumption benchmarking.
- Authorized external network connectivity.
- Concurrent multi-VM isolation.
- Production service lifecycle integration.

The results validate the integrated local TCP data path.
They do not constitute production readiness or a final
architecture decision.

External forwarding remains disabled.

## Stage 6: VM network runtime lifecycle

Date: 2026-12-03

### Motivation

The previous implementation retained a shared network stack
and independent TCP session contexts across VM transport
connections.

Transport disconnection did not directly cancel established
TCP sessions.

The network runtime lifecycle was introduced to associate
network resources and TCP sessions with a specific authorized
VM transport connection.

### Implementation

Each authorized VM transport connection receives an
independent network runtime.

The runtime owns:

- Transport context.
- TAP switch.
- gVisor network stack.
- TCP session manager.
- Internal HTTP service.
- Internal UDP service.
- Internal DNS services over UDP and TCP.

The Hyper-V listener and VM authorization remain associated
with the host process.

The host continues to process one authorized VM transport
connection at a time.

### Runtime admission and cancellation

The independent lifecycle package coordinates handler
admission, context cancellation, and resource cleanup.

TCP handlers are admitted before endpoint creation and
released after connection cleanup and session release.

TCP session contexts are derived from the runtime context.

Stopping the runtime prevents new handler admission and
cancels its derived session contexts.

The existing session manager, destination policy, bounded
echo handler, and streaming relay are retained.

### Shutdown sequence

The controlled runtime shutdown performs the following steps:

1. Stop new handler admission.
2. Cancel the runtime context.
3. Close the transport connection.
4. Shut down internal network services.
5. Wait for admitted TCP handlers to release resources.
6. Wait for registered service workers to terminate.
7. Destroy the gVisor network stack.
8. Return to the Hyper-V connection acceptance loop.

The experimental runtime shutdown budget is 15 seconds.

A failed runtime shutdown is treated as fatal rather than
allowing a new runtime to start with potentially incomplete
cleanup.

The existing TCP session deadline remains ten seconds.

### Automated validation

The lifecycle package was validated through four automated
tests:

- Runtime shutdown and explicit handler release.
- Concurrent handler admission and shutdown.
- Independent runtime reconnection.
- Parent context cancellation.

Additional assertions verified:

- Cancellation propagation.
- Admission rejection after shutdown begins.
- Shutdown wait deadlines.
- Idempotent stop and release operations.
- Independent handler state across runtimes.

The concurrent admission test used 100 iterations with
32 competing workers per iteration.

All internal package tests passed with the Go race detector:

    go test -race -count=1 ./internal/...

The Windows AMD64 host build completed successfully.

### Host configuration

Build the Windows host binary from the experiment directory:

    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
        go build -trimpath \
        -o dist/controlled-connectivity-runtime-host.exe \
        ./cmd/host

Start the host in local relay test mode:

    .\controlled-connectivity-runtime-host.exe `
        -vm-id $vmId `
        -allow-tcp "192.168.127.1:9443" `
        -enable-local-relay-test

The existing persistent TAP interface and patched
gvforwarder configuration remain unchanged.

### Runtime acceptance

The runtime lifecycle was validated using three consecutive
authorized VM transport connections within the same
Windows host process.

| Test | Result |
| --- | --- |
| Independent runtime initialization | PASS |
| Internal service startup | PASS |
| Integrated TCP relay | PASS |
| Existing session timeout | PASS |
| Transport disconnect detection | PASS |
| Shutdown without active TCP sessions | PASS |
| Independent runtime reconnection | PASS |
| Persistent TAP configuration | PASS |
| HTTP connectivity recovery | PASS |
| Relay connectivity recovery | PASS |
| Disconnect with an active TCP handler | PASS |
| Runtime context cancellation propagation | PASS |
| Active relay handler cleanup | PASS |
| Internal service shutdown | PASS |
| gVisor stack destruction | PASS |
| Recovery after active session cancellation | PASS |
| Host process remains running | PASS |

### Runtime 1: Session timeout and shutdown

The first runtime established a TCP relay session.

The existing ten-second session timeout terminated the
session before the guest transport was disconnected.

The runtime subsequently shut down with zero active handlers.

All internal service workers terminated and stack destruction
completed successfully.

The Windows host returned to the connection acceptance loop.

### Runtime 2: Active session cancellation

The second runtime restored HTTP and TCP relay connectivity
without guest network reconfiguration.

The guest transport was deliberately disconnected approximately
three seconds after establishing an active TCP relay session.

The runtime reported one active handler when shutdown began.

The active session terminated with both its relay error and
context error reporting context cancellation.

The host recorded the following shutdown sequence:

    VM runtime stopping: active_handlers=1
    TCP local relay ended: ... error=context canceled context_error=context canceled
    VM runtime handlers and service workers drained
    VM runtime stopped
    VM runtime cleanup completed: runtime=2
    Waiting for authorized VM...

Cancellation occurred before the existing ten-second
session deadline.

All shutdown completion messages were recorded within the
same second as the transport disconnection.

No precise shutdown duration benchmark was performed.

### Runtime 3: Recovery after cancellation

A third independent runtime was established without restarting
the Windows host process.

All internal services were initialized again.

The subsequent TCP relay session started with one of eight
session slots occupied.

The session successfully transferred 24 bytes in each
direction and terminated with no relay or context error.

This validates reconnection and local TCP connectivity recovery
following cancellation of an established relay session.

### Validated host binary

- Platform: Windows AMD64.
- Binary: `controlled-connectivity-runtime-host.exe`.
- SHA256:
  `68aac64bc01d68d47943be88f7e1bcb7c6cd32df3f6b8f2f3fad45a9bc6072d7`

The SHA256 hash was verified after transferring the binary
to the Windows host.

### Remaining limitations

- Simultaneous cancellation of multiple active relay sessions.
- Cancellation during blocked write operations.
- Cancellation during TCP endpoint creation.
- Synchronization of late-starting gVisor forwarder handlers.
- Explicit runtime shutdown failure validation.
- Precise shutdown duration and resource consumption benchmarks.
- Host process shutdown through operating system signals.
- Concurrent multi-VM isolation.
- Production service lifecycle integration.
- Authorized external network connectivity.

The runtime lifecycle has been validated for an established
single active TCP relay session.

The results do not guarantee bounded cleanup for every
possible gVisor endpoint creation or shutdown condition.

External forwarding remains disabled.

## Stage 7: Runtime lifecycle hardening

Date: 2026-12-03

### Motivation

Stage 6 introduced independent network runtimes and
demonstrated cancellation of an established TCP relay
session following VM transport disconnection.

Stage 7 extends lifecycle validation to concurrent sessions,
abnormal relay termination, bounded shutdown coordination,
and controlled host process termination.

### Relay termination hardening

Relay-owned connection closure is synchronized using
`sync.Once`.

This prevents multiple full connection closure operations
initiated by concurrent relay cleanup paths.

The existing streaming implementation, fixed-size buffers,
TCP half-close behavior, and transfer accounting remain
unchanged.

Six additional automated tests validate:

- Cancellation during blocked write operations.
- Cancellation during blocked read operations.
- Context deadline expiration.
- Transfer failure propagation.
- Handling of an already canceled context.
- Half-close failure handling.

The tests use instrumented `net.Pipe` connections to
exercise controlled blocking I/O conditions.

All six tests passed 20 repeated runs with the Go race
detector enabled.

These tests validate relay component behavior rather than
native gVisor or Windows socket behavior under blocked writes.

### Concurrent runtime cancellation

An additional integration test combines the lifecycle,
session, and relay packages.

The test establishes eight simultaneous relay sessions
within a shared runtime context.

It validates:

- Admission of eight concurrent sessions.
- Rejection of an additional session at capacity.
- Cancellation propagation to all active sessions.
- Closure of all 16 relay-owned connections.
- Exactly-once relay connection closure.
- Complete runtime handler release.
- Complete session capacity release.
- Independent admission within a subsequent runtime.

The test passed 50 repeated runs with the Go race detector
enabled.

### Shutdown coordinator

The ordered runtime shutdown procedure was extracted into
a platform-independent lifecycle component.

The coordinator executes cleanup steps sequentially within
a shared context deadline.

It preserves the original cleanup error and identifies
the failed or blocked shutdown step.

Subsequent cleanup steps are not started after a failure
or cancellation.

Five automated tests validate:

- Ordered shutdown execution.
- Shutdown step failure.
- Handling of a blocked cleanup operation.
- Shutdown deadline enforcement.
- Handling of an already canceled shutdown context.

All five tests passed 20 repeated runs with the Go race
detector enabled.

A cleanup operation that does not observe cancellation may
remain active after the coordinator returns.

The host must therefore treat incomplete runtime cleanup
as fatal and must not reuse the affected runtime.

### Runtime shutdown integration

The host runtime uses the shutdown coordinator to execute
five ordered cleanup steps:

1. Close transport.
2. Stop internal services.
3. Drain admitted handlers.
4. Drain service workers.
5. Destroy network stack.

Each step reports its measured execution duration.

The runtime additionally reports its total shutdown duration
and remaining active handler count.

The existing experimental shutdown budget remains
15 seconds.

A failed runtime shutdown prevents subsequent runtime
initialization by terminating the host process.

### Controlled host process shutdown

The Windows host now derives its process context from
`signal.NotifyContext` and `os.Interrupt`.

Each VM network runtime derives its context from the
host process context.

Process cancellation:

- Closes the Hyper-V listener.
- Interrupts a pending connection acceptance operation.
- Cancels active runtime and TCP session contexts.
- Closes the active transport connection.
- Executes the controlled runtime shutdown sequence.

Runtime cleanup retains an independent shutdown deadline,
allowing cleanup to proceed after process cancellation.

Transport and listener cancellation callbacks are
synchronized with their respective owning functions.

A successful process shutdown returns exit code zero.

### Automated validation

All internal package tests passed with the Go race detector:

    go test -race -count=1 ./internal/...

The Windows host static analysis completed successfully:

    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
        go vet ./cmd/host

The Windows AMD64 host build completed successfully.

### Host configuration

Build the Windows host binary from the experiment directory:

    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
        go build -trimpath \
        -o dist/controlled-connectivity-hardened-host.exe \
        ./cmd/host

Start the host in local relay test mode:

    .\controlled-connectivity-hardened-host.exe `
        -vm-id $vmId `
        -allow-tcp "192.168.127.1:9443" `
        -enable-local-relay-test

The existing persistent TAP interface and guest connector
configuration remain unchanged.

### Integrated Hyper-V acceptance

| Test | Result |
| --- | --- |
| Windows binary integrity verification | PASS |
| Eight concurrent TCP relay sessions | PASS |
| Additional session rejected at capacity | PASS |
| Disconnect with eight active handlers | PASS |
| Cancellation of all eight session contexts | PASS |
| Completion of all five shutdown steps | PASS |
| Shutdown duration instrumentation | PASS |
| Active handler count returned to zero | PASS |
| Host remains running after guest disconnect | PASS |
| Independent runtime recovery | PASS |
| Controlled host shutdown with active sessions | PASS |
| Controlled host shutdown while waiting for VM | PASS |

All 12 acceptance criteria passed.

### Concurrent session cancellation

Eight concurrent TCP relay sessions were established
within the same VM network runtime.

Each session successfully transferred 21 bytes in both
directions before transport disconnection.

An additional TCP session was rejected with:

    TCP session rejected: ... error=session capacity reached

The runtime reported eight active handlers when the
guest transport was deliberately disconnected.

All eight relay sessions terminated with:

    error=context canceled context_error=context canceled

All five runtime shutdown steps completed successfully.

The final runtime handler count was zero.

The Windows host remained running and returned to the
connection acceptance loop.

### Runtime recovery

A new independent runtime was established without restarting
the Windows host process.

The subsequent relay session started with one of eight
session slots occupied.

The session successfully transferred 33 bytes in both
directions and terminated without a transfer or context error.

This validates connectivity recovery after cancellation
of all eight concurrent relay sessions.

### Controlled host shutdown with active sessions

Four concurrent TCP relay sessions were established
within the second runtime.

Each session successfully transferred 24 bytes in both
directions.

The Windows host was interrupted using Ctrl+C while the
guest connector remained active.

All four relay sessions terminated with context cancellation.

The sessions completed their cleanup before the controlled
runtime shutdown procedure began.

All five runtime shutdown steps completed successfully.

The Windows host reported:

    VM runtime cleanup completed: runtime=2
    Host process stopped

The process returned exit code zero.

### Controlled host shutdown while waiting for VM

The Windows host was started without an active guest
connector.

The host was interrupted while waiting for an authorized
VM connection.

The host reported:

    Host process shutdown requested
    Host process stopped

The process returned exit code zero.

### Observed runtime shutdown durations

| Shutdown scenario | Duration | Remaining handlers |
| --- | ---: | ---: |
| Guest disconnect with eight active sessions | 4.0202 ms | 0 |
| Host interrupt following four session cancellations | 737.2 us | 0 |

For the guest disconnect scenario, the individual measured
shutdown step durations were:

| Shutdown step | Duration |
| --- | ---: |
| Close transport | 0 s |
| Stop internal services | 865.9 us |
| Drain admitted handlers | 0 s |
| Drain service workers | 0 s |
| Destroy network stack | 348.1 us |

Reported zero durations reflect the effective timing
resolution and do not imply zero execution cost.

The measurements represent individual acceptance test
observations, not a performance benchmark.

The two shutdown scenarios are not directly comparable
because process cancellation terminated the active sessions
before runtime shutdown timing began in the second scenario.

### Validated host binary

- Platform: Windows AMD64.
- Binary: `controlled-connectivity-hardened-host.exe`.
- SHA256:
  `7119291415346e8a2002fd6d71d6f8aa8bc8f5e9145ee94d0a5978910c50cc79`

The SHA256 hash was verified after transferring the binary
to the Windows host.

### Identified upstream limitations

The pinned gVisor TCP forwarder starts request handlers
asynchronously.

The current runtime admission mechanism cannot account
for a forwarder handler before its goroutine starts.

Consequently, a pending handler may start after runtime
admission has been stopped.

The pinned gVisor endpoint creation implementation also
waits for TCP handshake completion without accepting a
cancellation context.

Direct cancellation of a pending TCP endpoint creation
is therefore not currently implemented.

Potential future upstream improvements include:

- Synchronous admission of actual forwarder requests.
- Context-aware TCP endpoint creation.
- Explicit forwarder shutdown and drain semantics.

No additional gVisor dependency patch was introduced
during this stage.

### Remaining limitations

- Synchronization of late-starting gVisor forwarder handlers.
- Cancellation during TCP endpoint creation.
- Integrated cancellation during blocked gVisor writes.
- Complete propagation of internal service shutdown errors.
- Host-level fault injection for incomplete runtime cleanup.
- Bounded cancellation callback completion before runtime
  shutdown begins.
- Windows Service Control integration.
- Operating system shutdown and forced process termination.
- Repeated performance and resource consumption benchmarks.
- Concurrent multi-VM isolation.
- Authorized external network connectivity.

The shutdown coordinator was validated using automated
fault injection.

Actual Windows host termination after a deliberately
blocked gVisor shutdown was not tested.

The runtime remains experimental.

External forwarding remains disabled.
