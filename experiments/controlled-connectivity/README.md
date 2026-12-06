# Controlled Connectivity Experiment

## Objective

Evaluate transparent and user-configurable network connectivity
between Windows hosts and Hyper-V Linux virtual machines using
existing userspace networking components.

The experiment evaluates the preferred architecture candidate
for hyperv-connect.

It is not a production-ready implementation.

## Current Status

Validated on 2026-12-05.

The experiment demonstrates authorized external IPv4 TCP
connectivity, native host address resolution, automatic guest
IPv4 configuration, transport recovery, and controlled runtime
shutdown in a real Hyper-V environment.

External UDP forwarding and concurrent multi-VM operation
remain unimplemented.

See the [Technology Evaluation](../../docs/evaluation.md) for
historical experiment results and the
[Compatibility Baseline](tests/acceptance/COMPATIBILITY.md)
for the validated environment.

## Architecture

The experiment selectively integrates existing networking
components and native operating system capabilities.

```mermaid
flowchart TD
    subgraph Guest["Linux guest"]
        A["Native applications"]
        B["Linux networking"]
        C["Persistent TAP interface"]
        D["gvforwarder"]

        A <--> B
        B <--> C
        C <--> D
    end

    E["Hyper-V sockets"]

    subgraph Host["Windows host"]
        F["VM authorization"]
        G["Independent gVisor runtime"]
        H["Network policy"]
        I["TCP session manager"]
        J["Streaming relay"]
        K["DHCP and DNS services"]
        L["Native TCP transport"]
        M["Native host resolver"]
        N["Declarative configuration"]

        N --> F
        N --> H
        F <--> G
        G <--> H
        G <--> K
        H <--> I
        I <--> J
        J <--> L
        K <--> M
    end

    O["Existing network infrastructure"]

    D <--> E
    E <--> F
    L <--> O
    M <--> O
```

The connector does not implement a custom TCP/IP stack,
kernel driver, application authentication protocol, or
TLS interception mechanism.

See [Architecture](../../docs/architecture.md) for the
complete architectural context.

## Implementation Structure

| Package | Responsibility |
| --- | --- |
| `cmd/host` | Windows host integration and runtime coordination |
| `internal/config` | Declarative configuration and VM assignments |
| `internal/policy` | Independent protocol and destination policies |
| `internal/dnsproxy` | Guest-facing DNS and native address resolution |
| `internal/transport` | Native TCP and experimental UDP transport |
| `internal/externalrelay` | Policy-controlled external TCP relay |
| `internal/relay` | Bidirectional streaming and connection ownership |
| `internal/session` | Session admission and resource limits |
| `internal/lifecycle` | Runtime admission, cancellation, and shutdown |
| `internal/echo` | Bounded local TCP echo testing |
| `tests/acceptance` | Real Hyper-V acceptance scripts and documentation |

Transport components and active runtime capabilities are
evaluated independently.

The presence of an experimental transport implementation
does not imply that the corresponding protocol is available
through the host runtime.

## Prerequisites

- Windows host with Hyper-V support.
- Linux virtual machine with Hyper-V socket support.
- Authorized host-guest connectivity environment.
- Go development environment.
- Nix or an equivalent reproducible guest connector build.
- Appropriate guest privileges for TAP interface setup.
- Explicitly authorized external test destinations.

The repository development environment is available through
Nix, Dev Containers, and GitHub Codespaces.

Initial installation and guest network setup may require
administrative privileges.

Administrator-free daily operation remains a project
requirement.

## Build

From the experiment directory:

```sh
mkdir -p dist

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath \
    -o dist/controlled-connectivity-host.exe \
    ./cmd/host/
```

Build the Windows integration test executable:

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go test -c \
    -o dist/controlled-connectivity-host.test.exe \
    ./cmd/host/
```

Record artifact checksums before transferring binaries:

```sh
sha256sum \
    dist/controlled-connectivity-host.exe \
    dist/controlled-connectivity-host.test.exe
```

## Declarative Configuration

The host supports a versioned YAML configuration containing
virtual machine assignments and reusable network policies.

### Restrictive Profile

The following example uses a synthetic VM identifier and
documentation-only network addresses.

Replace them with appropriate local values before execution.

```yaml
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: restricted

policies:
  restricted:
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.10
          ports:
            - 443
            - 8080
        - action: deny
          destination: 192.0.2.50
    udp:
      default: deny
    dns:
      resolver: host
```

Documentation-only addresses are not operational test targets.

### Permissive Profile

A deliberately permissive TCP policy can be configured
without individual destination allowlisting.

```yaml
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: developer

policies:
  developer:
    tcp:
      default: allow
    udp:
      default: deny
    dns:
      resolver: host
```

This profile permits supported external TCP destinations
subject to the connector's destination validation and
existing host and network controls.

It does not enable external UDP forwarding.

### Policy Semantics

- Virtual machines must be explicitly authorized.
- Each virtual machine references a named network profile.
- TCP and UDP policies are evaluated independently.
- Unspecified protocol defaults deny forwarded traffic.
- Explicit default-allow policies are supported.
- Destinations accept IPv4 addresses and CIDR prefixes.
- Ports accept individual values and inclusive ranges.
- An omitted or empty port list matches all valid ports.
- Explicit deny rules take precedence over allow rules.
- DNS resolution is configured independently per profile.
- Invalid configurations are rejected before host startup.
- Explicit and implicit YAML null values are rejected.
- Optional configuration fields must be omitted rather
  than assigned null values.

The configured policy limits connectivity through the
connector. It does not replace existing host or organizational
security controls.

## Operating Modes

The host supports mutually exclusive forwarding modes.

| Mode | Activation |
| --- | --- |
| Audit | Default |
| Local TCP echo | `-enable-local-test-forwarding` |
| Local TCP relay | `-enable-local-relay-test` |
| External TCP | `-enable-external-tcp-test` |

Audit mode evaluates forwarded TCP requests without
establishing external TCP connections.

Local echo and local relay modes retain the earlier
isolated test behavior.

External TCP forwarding requires explicit activation.

Native host DNS resolution is controlled independently
by the assigned network profile.

### Declarative Host Startup

In Windows PowerShell:

```powershell
.\controlled-connectivity-host.exe `
    -config config.yaml `
    -enable-external-tcp-test
```

For audit mode, omit the external forwarding flag.

The local configuration file must remain outside publicly
committed source and documentation.

### Legacy CLI

The original single-VM configuration remains available
for isolated tests and diagnostics.

```powershell
.\controlled-connectivity-host.exe `
    -vm-id $vmId `
    -allow-tcp "192.168.127.1:9443" `
    -enable-local-relay-test
```

The legacy CLI cannot be combined with `-config`.

Declarative configuration does not support the local echo
and local relay test modes.

## Guest Integration

### Guest Connector

The experiment uses the existing gvforwarder implementation
with an optional TAP persistence patch.

The patch has been submitted upstream:

- [Issue #798](https://github.com/containers/gvisor-tap-vsock/issues/798)
- [Pull request #799](https://github.com/containers/gvisor-tap-vsock/pull/799)

Build the patched connector from the repository root:

```sh
nix build .#gvforwarder --no-update-lock-file
```

The Nix package uses pinned sources and applies the
documented persistence patch.

### Guest Network

| Property | Experimental value |
| --- | --- |
| TAP interface | `tap0` |
| MTU | 1500 |
| IPv4 subnet | `192.168.127.0/24` |
| Gateway | `192.168.127.1` |
| Expected guest IPv4 address | `192.168.127.2/24` |
| DNS server | `192.168.127.1` |

The interface name is configurable on the guest.

### Manual Guest Setup

Create the persistent interface if it does not already exist:

```sh
sudo ip tuntap add dev tap0 mode tap
sudo ip link set dev tap0 mtu 1500 up
```

Start the patched guest connector:

```sh
sudo ./gvforwarder \
    -iface tap0 \
    -mtu 1500 \
    -persist \
    -preexisting \
    -stop-if-exist="" \
    -url vsock://2:1024/connect
```

In a separate guest shell, request IPv4 configuration using
an available DHCP client:

```sh
sudo dhcpcd -4 -d -t 15 tap0
```

Adapt DHCP client integration to the guest distribution.

Do not run competing network managers or DHCP clients
on the same interface.

The manual setup is intended for experimental acceptance.

Declarative installation, TAP configuration, DHCP lifecycle,
and guest service management remain integration work.

## Internal Network Services

| Service | Address |
| --- | --- |
| HTTP diagnostic service | `192.168.127.1:8080/tcp` |
| UDP echo service | `192.168.127.1:9000/udp` |
| DNS | `192.168.127.1:53/udp` |
| DNS | `192.168.127.1:53/tcp` |
| DHCP | Virtual IPv4 network |

The HTTP diagnostic service returns:

```text
PASS: native TCP networking
```

The local DNS gateway record is:

```text
gateway.hyperv-connect.test
```

Internal services have independent service behavior.

Forwarded destination policies do not replace the
configuration of these services.

## Native Host Address Resolution

Named profiles support the following resolver settings:

| Resolver | Behavior |
| --- | --- |
| `disabled` | Local gateway records only |
| `host` | Local records and supported native host address lookups |

The default is `disabled`.

The guest DNS service supports requests over UDP and TCP.

External address lookups reuse the native Windows resolver
without requiring hardcoded DNS server addresses.

The implementation supports address lookup interfaces for
A and AAAA records.

Positive native A resolution has been validated in a real
Hyper-V environment.

Positive native AAAA resolution remains unvalidated outside
component tests.

The service is not a general-purpose DNS forwarding server.

DNS response TTL values are synthesized. Native lookup errors
do not reliably distinguish NXDOMAIN from NODATA.

## External TCP Forwarding

The generic IPv4 gateway processes forwarded TCP requests
without registering each external destination as a virtual
network address.

The external data path evaluates the assigned network policy,
admits the session, establishes a native host TCP connection,
and relays the bidirectional byte stream.

TCP half-close and context cancellation are supported.

Application authentication and encrypted application
protocols remain the responsibility of the communicating
applications.

Compatibility with individual applications must be validated
separately.

## Experimental Resource Limits

| Resource | Current setting |
| --- | --- |
| Pending TCP requests | 32 |
| Active TCP sessions | 8 |
| Local test session deadline | 10 seconds |
| Local echo payload limit | 64 KiB |
| External TCP connection timeout | 5 seconds |
| External TCP session lifetime | No fixed lifetime |
| External TCP inactivity timeout | 5 minutes |
| Relay copy buffer per direction | 32 KiB |
| Runtime shutdown budget | 15 seconds |
| DNS lookup timeout | 5 seconds |
| Concurrent native DNS lookups | 32 |
| Maximum DNS UDP response size | 1232 bytes |

These settings are experimental implementation parameters.

They are not production capacity targets or performance
guarantees.

## Runtime Lifecycle

Each authorized transport receives an independent network
runtime.

The current host accepts one authorized VM transport at a
time, although the configuration supports multiple VM
assignments.

Transport interruption cancels the affected runtime.

Cleanup proceeds in the following order:

1. Close the transport connection.
2. Stop internal services.
3. Drain admitted TCP handlers.
4. Drain service workers.
5. Destroy the network stack.

New runtime initialization occurs only after successful
cleanup of the previous runtime.

Incomplete cleanup is treated as fatal.

Controlled host shutdown is supported through Ctrl+C.

Windows Service Control integration remains unimplemented.

## Regression Testing

Run platform-independent tests:

```sh
go test -race -count=1 -timeout=120s ./internal/...
```

Run static analysis:

```sh
go vet ./internal/...

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go vet ./cmd/host/...
```

Run the Windows integration test executable:

```powershell
.\controlled-connectivity-host.test.exe `
    "-test.v" `
    "-test.count=1" `
    "-test.timeout=120s"
```

The repository includes a GitHub Actions workflow for Linux
regression, Windows integration tests, and build verification.

The first CI execution remains pending.

## Hyper-V Acceptance

The reusable acceptance suite includes:

- Windows host regression and artifact verification.
- Guest network configuration checks.
- Local HTTP and DNS verification.
- Native host address resolution.
- External TCP acceptance and negative policy checks.
- Transport interruption and recovery.
- Controlled host shutdown.
- Machine-readable TAP reports.

See the [Acceptance Runbook](tests/acceptance/README.md)
for execution instructions.

See the [Compatibility Baseline](tests/acceptance/COMPATIBILITY.md)
for validated versions and recorded results.

## Application Compatibility

The controlled connectivity experiment has successfully
supported representative developer applications in a
real Hyper-V environment.

Validated application workflows include:

| Capability | Result |
| --- | --- |
| Authorized CNTLM proxy connectivity | PASS |
| HTTP and HTTPS application requests | PASS |
| HTTP CONNECT and TLS 1.3 | PASS |
| HTTP/2 | PASS |
| Git repository discovery and cloning | PASS |
| Nix flake and binary cache access | PASS |
| Nix package provisioning | PASS |
| Pinned Nix development environments | PASS |
| Go module retrieval and verification | PASS |
| Go internal package tests | PASS |
| Container registry access | PASS |
| OCI image retrieval and inspection | PASS |

The evaluated application workflows required no changes
to the existing networking implementation.

Application-specific configuration remains the
responsibility of the guest operating system.

Detailed results and integration requirements are
maintained in the
[application compatibility baseline](APPLICATION-COMPATIBILITY.md).

Managed service integration, automatic recovery, Docker
daemon operation, and running container connectivity
remain subject to further evaluation.

## Known Limitations

- External UDP forwarding is not integrated.
- IPv6 packet forwarding is not implemented.
- Broader DNS record support remains open.
- Concurrent multi-VM runtime operation is not implemented.
- QUIC and HTTP/3 compatibility remain unvalidated.
- Application-specific proxy and developer workload acceptance
  remain outstanding.
- Pending gVisor TCP endpoint creation cannot be canceled
  directly through the current forwarder API.
- Late-starting gVisor forwarder handlers are not fully
  accounted for by runtime admission.
- Integrated blocked-write cancellation remains unvalidated.
- Complete internal service shutdown error propagation
  remains open.
- Exceptional runtime cleanup requires further validation.
- Recovery after network, VPN, and operating system changes
  requires further evaluation.
- Declarative guest network and service integration remains open.
- Sustained throughput and resource consumption have not
  been comprehensively evaluated.

## Security and Evidence Handling

hyperv-connect provides configurable connectivity rather
than an independent enterprise security platform.

Existing host and network restrictions remain applicable.

Use authorized environments and appropriate test destinations.

Never commit private VM identifiers, credentials, local network
configuration, generated binaries, or sensitive runtime logs.

Successful connectivity alone does not demonstrate
organizational policy compliance.

## Related Documentation

- [Requirements](../../docs/requirements.md)
- [Architecture](../../docs/architecture.md)
- [Technology Evaluation](../../docs/evaluation.md)
- [Roadmap](../../docs/roadmap.md)
- [Architecture Decisions](../../docs/adr/README.md)
