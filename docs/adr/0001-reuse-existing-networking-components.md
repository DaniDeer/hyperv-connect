# ADR 0001 – Reuse Existing Networking Components

## Status

Accepted

## Date

2026-12-05

## Context

hyperv-connect aims to provide lightweight and transparent
network connectivity for Hyper-V Linux virtual machines.

Implementing custom networking components would increase
development complexity, maintenance requirements, and
compatibility risks.

Existing networking technologies provide reusable transport,
network stack, socket, and operating system integration
capabilities.

## Considered Alternatives

- Implement a custom network stack.
- Implement custom kernel-level networking components.
- Adopt an existing networking solution without modification.
- Selectively integrate established networking components
  and native operating system capabilities.

## Decision

Prefer established networking components and native operating
system capabilities over custom implementations.

Use Go for the connector-specific integration logic.

Reuse existing implementations for:

- Network and transport protocols.
- Virtual network processing.
- Native Windows socket communication.
- Hyper-V socket transport.
- Native Linux network interfaces.
- Operating system address resolution.

Introduce custom integration code only where necessary to
satisfy documented project requirements.

Prefer upstream contributions over permanent dependency forks.

Evaluate dependencies against functional coverage, complexity,
maintenance, compatibility, licensing, and lifecycle behavior.

Projects such as VPNKit, wsl-vpnkit, and Px provide useful
references but do not prescribe the final implementation.

## Consequences

- Reduced custom networking implementation.
- Reduced protocol implementation and maintenance effort.
- Dependency compatibility becomes an explicit concern.
- Upstream limitations may affect connector behavior.
- Relevant dependency updates require regression testing.
- Temporary patches must remain documented and reproducible.

This decision establishes a development principle rather
than selecting the final production networking architecture.

## References

- [Requirements](../requirements.md)
- [Architecture](../architecture.md)
- [Technology Evaluation](../evaluation.md)
