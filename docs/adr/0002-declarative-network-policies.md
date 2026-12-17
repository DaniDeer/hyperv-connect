# ADR 0002 – Declarative Network Policies

## Status

Accepted for the experimental implementation

## Date

2026-12-05

## Context

Different Hyper-V virtual machines may require different
network connectivity profiles.

The original controlled connectivity experiment used
individual destination addresses and ports.

This approach was sufficient for initial feasibility tests
but does not provide a practical configuration model for
general developer workloads.

hyperv-connect is a networking connector, not an enterprise
firewall or centralized security management platform.

## Considered Alternatives

- Individual destination allowlists only.
- Unconditionally permissive forwarding.
- Application-specific connectivity configuration.
- Declarative, reusable network policy profiles.

## Decision

Use declarative network policy profiles with explicit
virtual machine assignments.

Separate VM authorization from network access policy.

Support independent TCP and UDP policy evaluation.

The configuration model supports:

- Named network policy profiles.
- Explicit VM-to-policy assignments.
- Independent protocol default actions.
- IPv4 address and CIDR destination matching.
- Individual ports and inclusive port ranges.
- Explicit allow and deny rules.
- Deny precedence.
- Per-profile DNS resolver configuration.

Unspecified policies default to denying forwarded traffic.

Explicitly configured permissive profiles are supported
without requiring individual destination allowlisting.

Validate the complete configuration before runtime activation.

Compile policy assignments before accepting VM connections.

Keep network policy evaluation independent of the underlying
transport implementation.

Connector policies define the connectivity permitted through
hyperv-connect. They do not override existing operating
system, firewall, VPN, proxy, or organizational restrictions.

## Consequences

- Restrictive and permissive connectivity profiles use
  the same configuration model.
- Multiple virtual machines may reference reusable profiles.
- Configuration errors are detected before runtime activation.
- Protocol authorization can be evaluated independently.
- Network configuration remains reproducible.
- Existing network infrastructure remains authoritative.

The configuration model supports multiple VM assignments.

Concurrent multi-VM runtime operation remains an independent
implementation and validation requirement.

UDP policy support does not establish external UDP forwarding
support.

The YAML configuration format remains experimental and may
evolve before a stable release.

## Validation

Declarative VM assignments, IPv4 destination rules, port
rules, default-deny behavior, and deny precedence have been
validated through automated tests.

External TCP policy enforcement has additionally been
validated in a real Hyper-V environment.

## References

- [Requirements](../requirements.md)
- [Architecture](../architecture.md)
- [Controlled Connectivity](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/controlled-connectivity/README.md)
