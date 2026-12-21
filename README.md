# hyperv-connect

Lightweight, transparent networking and host-guest connectivity
for Hyper-V Linux virtual machines.

## Overview

hyperv-connect aims to provide reliable connectivity between
Windows hosts and Linux guests across different network
environments, including authorized VPN environments.

The project prioritizes existing technologies and native
operating system capabilities over custom implementations.

The core architecture is intended to remain independent
of individual Linux distributions and application frameworks.

## Goals

- Transparent networking for guest applications.
- Support for TCP, UDP, DNS, and modern application protocols.
- Minimal implementation complexity and dependencies.
- Support for Wi-Fi, Ethernet, and authorized VPN environments.
- Administrator-free daily operation after initial setup.
- Support for multiple virtual machines.
- Automatic reconnection and network recovery.
- Optional host-guest file sharing.
- Secure and policy-compliant connectivity.
- Distribution-independent Linux integration.
- Reproducible builds and declarative configuration.

Detailed functional, protocol, security, and operational
requirements are maintained in [Requirements](docs/requirements.md).

## Project Status

**Maintained, qualified single-VM baseline; no versioned release has been published.**

The project transition and observability integration are merged
on `main`. The current baseline is qualified for the documented
single-VM Windows and NixOS environment and acceptance scope.

The selected implementation uses Hyper-V socket transport,
an existing userspace networking stack, persistent guest TAP
integration, and policy-controlled native host connectivity.

The current development scope focuses on secure and reliable
single-VM connectivity.

Concurrent multi-VM operation remains a future qualification
and development milestone.

No production release is currently available.

### Implemented Capabilities

- Native Hyper-V socket transport and VM identity validation.
- Ethernet networking through a persistent Linux TAP interface.
- Isolated IPv4 networking using existing gVisor components.
- DHCP-based guest IPv4 configuration.
- Gateway-local TCP, UDP, ICMP, and DNS services.
- Declarative VM-to-network-policy assignments.
- Protocol-specific destination and port policies.
- Policy-controlled external IPv4 TCP forwarding.
- Policy-controlled external IPv4 UDP unicast forwarding.
- Native host address resolution through guest DNS services.
- DNS resolution over TCP and UDP.
- Configurable per-runtime TCP and UDP flow admission.
- Bounded TCP handshake and internal service admission.
- Shared DNS lookup capacity and managed DHCP processing.
- UDP flow expiration and subsequent tuple recovery.
- Managed runtime lifecycle and controlled process shutdown.
- Automatic transport reconnection.
- Declarative NixOS guest integration.
- Reproducible guest forwarder packaging.
- Structured forwarding audit events and local metric snapshots.
- OpenTelemetry-based metrics and tracing instrumentation.

External forwarding requires explicit activation and remains
subject to the configured network policy.

### Qualification Status

Native Hyper-V research acceptance has demonstrated:

- Authorized external TCP and UDP connectivity.
- Protocol-specific policy enforcement.
- UDP datagram transfer and accounting.
- UDP idle expiration and tuple recovery.
- TCP regression compatibility.
- Local observability and runtime shutdown evidence.

These results apply to the qualified research checkpoint.

The final native observability acceptance was run on
`c42c3edc0faf447943ab0bbb5146a286b60b7885` (tree
`cc4802d7527fe02c30c690420457b97c41d1e605`). It recorded
45 passed, 0 failed, and 8 contract-defined skips. The final
PR #6 head and merged `main` were subsequently qualified by
hosted CI; the merged-main workflow `50671966306` passed the
canonical, Linux ARM64, Windows AMD64, and Nix integration
jobs and deployed GitHub Pages. The post-native PR head
change records qualification evidence in documentation.

This qualification does not establish support for every
network environment or application workload. Known limits
and pending requirements remain documented in the
[Architecture](docs/architecture.md),
[Technology Evaluation](docs/evaluation.md), and
[Roadmap](docs/roadmap.md).

### Current Development Priorities

- Complete managed host operational qualification.
- Complete declarative enterprise DNS integration.
- Integrate hyperv-connect into the NixOS Developer Platform.

### Remaining Scope

Additional implementation or qualification is required for:

- Concurrent multi-VM operation and isolation.
- IPv6 forwarding.
- Broader DNS protocol support.
- QUIC and HTTP/3 compatibility.
- Container and development workload compatibility.
- Sustained throughput and resource consumption.
- Recovery across network and VPN changes.
- Production deployment and release qualification.

Historical research remains available in the
[archived experiments](https://github.com/DaniDeer/hyperv-connect/blob/bb59de0431e7b8a672d47ed3b06c8c781af3b603/experiments/README.md),
[technology evaluation](docs/evaluation.md), and
[compatibility baseline](tests/acceptance/COMPATIBILITY.md).

## Design Principles

- Evaluate before implementing.
- Prefer native operating system capabilities.
- Reuse established networking components.
- Minimize implementation complexity and dependencies.
- Avoid custom kernel drivers and network stacks.
- Prefer generic transport mechanisms.
- Use secure defaults and least privilege.
- Respect existing host and organizational security policies.

## Development

The project uses Go, Nix, Dev Containers, and GitHub Codespaces.

Open the repository in a Dev Container or GitHub Codespace
to initialize the development environment automatically.

Alternatively, use Nix directly:

```sh
nix develop
```

Run the canonical quality gates from the repository root:

```sh
nix develop --no-update-lock-file --command ./scripts/verify-all.sh
```

Native Hyper-V acceptance requires a suitable Windows host
and Linux guest.

See [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines
and the [acceptance runbook](tests/acceptance/README.md)
for native integration validation.

## Documentation

- [Requirements](docs/requirements.md)
- [Architecture](docs/architecture.md)
- [Technology Evaluation](docs/evaluation.md)
- [Roadmap](docs/roadmap.md)
- [Architecture Decision Records](docs/adr/README.md)

## License

Licensed under the [Apache License 2.0](LICENSE).
