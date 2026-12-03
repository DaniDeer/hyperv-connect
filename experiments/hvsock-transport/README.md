# Hyper-V Socket Transport

## Objective

Validate bidirectional communication between a Windows Hyper-V
host and a Linux guest without an Ethernet connection.

## Implementation

- Windows host: `Microsoft/go-winio`
- Linux guest: `mdlayher/vsock`
- Native Hyper-V socket transport.
- Host-side VM identity validation.
- Fixed HELLO/ACK message exchange.

## Build

Run from this experiment directory using the project development
toolchain:

```bash
mkdir -p dist

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath \
    -o dist/hvsock-test-host.exe ./cmd/host

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath \
    -o dist/hvsock-test-guest ./cmd/guest
```

## Test Procedure

1. Prepare an authorized Hyper-V test environment.
2. Register the corresponding Hyper-V communication service.
3. Transfer the binaries to the host and guest.
4. Start the host executable with the authorized VM ID.
5. Execute the guest binary.
6. Verify successful communication on both sides.

## Results

Validated on 2026-12-03.

Test environment:

- Windows 11, x86_64.
- Hyper-V Generation 2.
- NixOS, x86_64.
- Linux kernel 6.18.64.
- Disconnected virtual Ethernet adapter.

Host:

```text
PASS: authorized guest communication
```

Guest:

```text
PASS: native Hyper-V socket communication
```

Bidirectional communication and positive VM identity validation
were successful.

No firewall, VPN configuration, or routing changes were required.

## Limitations

- Negative VM authorization tests remain pending.
- No network traffic forwarding.
- No TAP interface integration.
- No production service lifecycle management.
- No multi-VM isolation validation.

This experiment validates the transport only.
