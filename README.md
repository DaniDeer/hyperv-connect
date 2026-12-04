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

The networking architecture has not yet been selected.
No production-ready implementation is currently available.

### Validated Capabilities

Experimental validation has demonstrated:

- Native Hyper-V socket communication.
- Positive VM identity validation.
- Rejection of unauthorized virtual machines.
- Native Linux TAP and Ethernet networking.
- Isolated networking using existing gVisor components.
- Internal TCP, UDP, ICMP, and DNS communication.
- Destination-based TCP policy enforcement.
- Persistent TAP configuration across transport interruptions.
- Reproducible guest connector packaging with Nix.
- Automatic transport reconnection.
- Bidirectional TCP streaming relay.
- End-to-end payload integrity up to 8 MiB.
- Independent network runtimes per transport connection.
- Eight concurrent TCP relay sessions.
- Session capacity enforcement.
- Concurrent session cancellation and runtime recovery.
- Controlled runtime and Windows host process shutdown.

### Current Evaluation Priorities

The next architecture feasibility milestone focuses on:

- Authorized external TCP connectivity.
- Authorized external UDP connectivity.
- External DNS integration.
- Compatibility with QUIC and HTTP/3.
- Preservation of host and organizational network policies.

External network forwarding remains disabled in the
controlled connectivity experiment.

Successful isolated networking does not establish
external connectivity or organizational policy compliance.

The feasibility of authorized external connectivity must
be demonstrated before the current architecture candidate
can be considered viable for its intended use.

### Remaining Evaluation

Additional evaluation is required for:

- Outstanding network runtime lifecycle limitations.
- Concurrent multi-VM isolation.
- Docker and development tool compatibility.
- Declarative guest network configuration.
- Recovery after network, VPN, and operating system changes.
- Administrative and operational requirements.
- Sustained throughput and resource consumption.
- Production architecture suitability.

Existing technologies remain preferred over custom
networking components.

See the [experiments](experiments/README.md) and
[technology evaluation](docs/evaluation.md) for details.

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
