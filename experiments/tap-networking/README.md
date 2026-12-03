# Native TAP Networking

## Objective

Validate transparent Linux networking over native Hyper-V sockets
using an unmodified upstream guest forwarder.

## Implementation

- gvisor-tap-vsock gvforwarder v0.9.1.
- Native Linux TAP interface.
- Host-side VM identity validation.
- Isolated ARP and ICMP responder.
- No external network forwarding.

## Build

Run from this experiment directory:

```bash
mkdir -p dist

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath \
    -o dist/tap-test-host.exe ./cmd/host
```

## Results

Validated on 2026-12-03.

| Check | Result |
| --- | --- |
| Native TAP interface | Passed |
| Hyper-V socket transport | Passed |
| Ethernet frame transport | Passed |
| Positive VM identity validation | Passed |
| ARP resolution | Passed |
| Native Linux routing | Passed |
| ICMP echo | Passed |
| Packet loss | 0% (4 of 4 received) |
| Average round-trip time | 0.819 ms |

A standard Linux ping successfully reached the isolated virtual
gateway without application-specific configuration.

No firewall, VPN configuration, or host routing changes were required.

## Limitations

- Local ARP and ICMP only.
- TCP, UDP, and DNS remain untested.
- No external network forwarding.
- No negative VM authorization tests.
- No multi-VM isolation validation.
- Initial latency measurement, not a performance benchmark.

This experiment is not a production networking implementation.
