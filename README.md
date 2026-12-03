# hyperv-connect

Lightweight, transparent networking and host-guest connectivity
for Hyper-V Linux virtual machines.

## Overview

hyperv-connect aims to provide reliable connectivity between
Windows hosts and Linux guests across different network
environments, including VPNs.

The project prioritizes existing technologies and native
operating system capabilities over custom implementations.

## Goals

- Transparent networking for guest applications.
- Minimal implementation complexity and dependencies.
- Support for Wi-Fi, Ethernet, and VPN environments.
- Administrator-free daily operation after initial setup.
- Support for multiple virtual machines.
- Optional host-guest file sharing.
- Secure and policy-compliant connectivity.
- Distribution-independent Linux integration.

## Project Status

**Early development – technology evaluation.**

The networking architecture has not yet been selected.
No production-ready implementation is currently available.

Experimental validation has demonstrated:

- Native Hyper-V socket communication.
- Positive VM identity validation.
- Native Linux TAP networking using an unmodified gvforwarder.
- Isolated networking using existing gVisor components.
- Native TCP, UDP, ICMP, and DNS communication.
- Transparent access to internal network services.
- Destination-based TCP policy enforcement within an
  isolated experimental network.

External network forwarding remains disabled in the
controlled connectivity experiment.

External connectivity, host network policy compliance,
multi-VM isolation, automatic recovery, and application
compatibility require further evaluation.

Existing technologies remain preferred over custom
networking components.

See the [experiments](experiments/README.md) and
[technology evaluation](docs/evaluation.md) for details.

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

- [Architecture](docs/architecture.md)
- [Technology Evaluation](docs/evaluation.md)
- [Roadmap](docs/roadmap.md)

## License

Licensed under the [Apache License 2.0](LICENSE).
