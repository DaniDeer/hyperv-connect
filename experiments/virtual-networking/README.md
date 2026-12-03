# Virtual Networking

## Objective

Validate transparent application networking using existing
gvisor-tap-vsock and gVisor components without external forwarding.

## Implementation

- Unmodified gvforwarder v0.9.1.
- Native Linux TAP interface.
- Hyper-V sockets with VM identity validation.
- Upstream Ethernet switch and gVisor network stack.
- Local HTTP, UDP echo, and authoritative DNS services.
- No external network or DNS forwarding.

## Build

Run from this experiment directory:

```bash
mkdir -p dist

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath \
    -o dist/virtual-network-test-host.exe ./cmd/host
```

## Results

Validated on 2026-12-03.

| Check | Result |
| --- | --- |
| Hyper-V socket transport | Passed |
| Native TAP interface | Passed |
| gVisor integration | Passed |
| ARP and IPv4 | Passed |
| ICMP | Passed |
| TCP and HTTP | Passed |
| Bidirectional UDP | Passed |
| DNS over UDP | Passed |
| DNS over TCP | Passed |
| System DNS resolution | Passed |
| Transparent application access | Passed |
| Packet loss | 0% (4 of 4 received) |
| Average ICMP round-trip time | 0.542 ms |

The final application test succeeded without connector-specific
application settings:

```bash
curl --max-time 5 http://gateway.hyperv-connect.test:8080/
```

```text
PASS: native TCP networking
```

No firewall, VPN configuration, or host routing changes were required.

## Observations

- TAP configuration required restoration after restarting
  the experiment.
- UDP datagrams require an appropriate receiving client.
- Native DNS integration was successful using resolvconf.
- Upstream components can be integrated without registering
  external forwarding handlers.

## Limitations

- Local IPv4 networking only.
- External connectivity remains untested.
- Docker compatibility remains untested.
- Automatic reconnection remains untested.
- Negative VM authorization and multi-VM isolation remain untested.
- Initial latency measurement, not a performance benchmark.

This experiment is not a production networking implementation.
