# ADR 0004 – Hyper-V Socket-Based Userspace Networking

## Status

Proposed production architecture candidate

## Date

2026-12-05

## Context

hyperv-connect requires transparent networking for standard
Linux applications running in Hyper-V virtual machines.

The connector should minimize implementation complexity,
administrative requirements, and application-specific
configuration.

Several experiments have evaluated native Hyper-V sockets,
Linux TAP networking, existing userspace network stacks,
native host connectivity, and runtime lifecycle management.

The controlled connectivity experiment demonstrates a
working integration of these capabilities.

## Considered Alternatives

- Native Hyper-V virtual networking and NAT.
- Application-level proxy integration.
- Hyper-V socket-based userspace networking.
- Other established networking implementations.

Native Hyper-V networking remains preferable where it
satisfies the requirements with lower operational complexity.

Application-level proxies may complement transparent
networking but do not independently satisfy all application
transparency requirements.

## Decision

Continue development and feasibility evaluation using
Hyper-V socket-based userspace networking as the preferred
architecture candidate.

The experimental implementation integrates:

- Native Linux TAP interfaces.
- Existing gvforwarder Ethernet transport.
- Native Hyper-V sockets.
- go-winio host integration.
- Existing gVisor networking components.
- Declarative VM and network policy configuration.
- Native Windows TCP transport.
- Native host address resolution.
- Independent network runtime lifecycle management.

Preserve standard Linux application networking and avoid
application-specific connector modifications.

Reuse native operating system socket behavior for external
connections.

Keep distribution integration separate from the core
networking implementation.

Use NixOS as the initial declarative integration target.

## Validation Evidence

The controlled connectivity experiment has demonstrated:

- Native Hyper-V socket communication.
- VM identity validation and unauthorized VM rejection.
- Ethernet transport through a native Linux TAP interface.
- Automatic IPv4 configuration using DHCP.
- Authorized external IPv4 TCP forwarding.
- Native host address resolution.
- Bidirectional TCP streaming.
- Independent runtime cleanup and recovery.
- Controlled Windows host shutdown.

The experiments have also established reusable component,
Windows integration, and real Hyper-V acceptance tests.

## Consequences

- Standard guest applications can use native Linux sockets.
- The implementation avoids a custom kernel driver
  and a custom network stack.
- Existing networking dependencies require compatibility
  validation.
- Guest installation and lifecycle integration remain
  separate concerns.
- Host and organizational network controls remain applicable.

The following capabilities require further evaluation:

- External UDP forwarding.
- QUIC and HTTP/3.
- IPv6 forwarding.
- Concurrent multi-VM operation.
- Application-specific proxy compatibility.
- Representative developer workloads and Docker.
- Outstanding gVisor lifecycle limitations.
- Operating system and network change recovery.
- Administrative requirements.
- Sustained throughput and resource consumption.

The final production architecture decision remains pending.

This ADR does not establish production readiness or general
organizational policy compliance.

## References

- [Requirements](../requirements.md)
- [Architecture](../architecture.md)
- [Technology Evaluation](../evaluation.md)
- [Roadmap](../roadmap.md)
- [Compatibility Baseline](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/controlled-connectivity/tests/acceptance/COMPATIBILITY.md)
