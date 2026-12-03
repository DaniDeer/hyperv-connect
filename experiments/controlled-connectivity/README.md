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
