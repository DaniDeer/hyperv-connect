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

**Early development – technology evaluation.**

The current experiments demonstrate the feasibility of transparent
IPv4 networking and policy-controlled external TCP connectivity
using existing userspace networking components.

The final networking architecture has not yet been selected.
No production-ready implementation is currently available.

### Validated Capabilities

Experimental validation has demonstrated:

- Native Hyper-V socket communication.
- Positive VM identity validation and unauthorized VM rejection.
- Native Linux TAP and Ethernet networking.
- Isolated networking using existing gVisor components.
- Internal TCP, UDP, ICMP, and DNS communication.
- Declarative VM-to-network-policy assignments.
- Destination-based TCP policy enforcement.
- Automatic IPv4 configuration using DHCP.
- Policy-controlled external IPv4 TCP forwarding.
- Native host address resolution through guest DNS services.
- DNS resolution over TCP and UDP.
- Persistent TAP configuration across transport interruptions.
- Reproducible guest connector packaging with Nix.
- Automatic transport reconnection after host process restart.
- Transport recovery after guest connector restart.
- Bidirectional TCP streaming relay.
- End-to-end payload integrity up to 8 MiB in isolated relay tests.
- Independent network runtimes per transport connection.
- Eight concurrent TCP relay sessions in isolated runtime tests.
- Session capacity enforcement and concurrent session cancellation.
- Controlled runtime and Windows host process shutdown.
- Reusable automated regression and Hyper-V acceptance tests.
- Repeatable host and guest runtime startup.
- Authorized application proxy connectivity.
- HTTP, HTTPS CONNECT, TLS 1.3, and HTTP/2.
- Git repository discovery and cloning.
- Nix flake, package, and binary cache access.
- Repository-pinned Nix development environments.
- Go module retrieval and integrity verification.
- Container registry access and OCI image retrieval.

External TCP forwarding requires explicit activation and is
subject to the configured network policy.

### Current Evaluation Priorities

Stage 9 application compatibility evaluation is complete
within its defined experimental scope.

Current development focuses on Stage 10: declarative
platform and lifecycle integration.

The next evaluation priorities are:

- Declarative persistent guest network configuration.
- Managed host and guest runtime lifecycle.
- Native DHCP and network readiness integration.
- Automatic connection recovery.
- Declarative application proxy integration.
- Reproducible NixOS developer platform integration.
- Explicit container tooling and trust configuration.
- End-to-end platform acceptance.

The existing networking implementation remains the
validated experimental foundation.

Additional networking functionality will be introduced
when supported by demonstrated requirements.

### Remaining Evaluation

Additional evaluation is required for:

- Outstanding network runtime lifecycle limitations.
- Concurrent multi-VM isolation.
- IPv6 packet forwarding.
- Broader DNS protocol support.
- Docker and development tool compatibility.
- Recovery after network, VPN, and operating system changes.
- Administrative and operational requirements.
- Sustained throughput and resource consumption.
- Production architecture suitability.

Existing technologies remain preferred over custom
networking components.

See the [experiments](experiments/README.md),
[technology evaluation](docs/evaluation.md), and
[compatibility baseline](experiments/controlled-connectivity/tests/acceptance/COMPATIBILITY.md)
for details.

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

See [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines.

## Documentation

- [Requirements](docs/requirements.md)
- [Architecture](docs/architecture.md)
- [Technology Evaluation](docs/evaluation.md)
- [Roadmap](docs/roadmap.md)
- [Architecture Decision Records](docs/adr/README.md)

## License

Licensed under the [Apache License 2.0](LICENSE).
