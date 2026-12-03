
# Architecture

## Objective

Provide transparent network connectivity and optional host-guest
integration for Hyper-V Linux virtual machines with minimal
complexity and dependencies.

## Requirements

- Transparent networking for unmodified guest applications.
- Support for TCP, UDP, and DNS.
- Compatibility with Docker and common development tools.
- Support for Wi-Fi, Ethernet, and VPN environments.
- Support for multiple concurrent virtual machines.
- Automatic recovery after network changes and restarts.
- Administrator-free daily operation after initial setup.
- Optional file sharing independent of external connectivity.
- Standalone guest operation without host integration.

## Design Principles

- Evaluate before implementing.
- Prefer native operating system capabilities.
- Reuse existing components before developing alternatives.
- Minimize dependencies and implementation complexity.
- Avoid custom kernel drivers and network stacks.
- Keep platform-specific functionality isolated.
- Use secure defaults and least privilege.

## System Boundaries

| Component | Responsibility |
| --- | --- |
| Windows host | Host-side connectivity and integration |
| Linux guest | Native application networking |
| Connector | Host-guest integration where required |
| External network | Existing network and proxy infrastructure |

Host-guest communication must be authenticated and authorized.
Virtual machines must be isolated from one another.

The connector must respect existing host and organizational
security policies.

## Architecture Status

The networking architecture has not yet been selected.

Native Hyper-V networking and existing userspace networking
solutions will be evaluated before introducing custom components.

See [Technology Evaluation](evaluation.md) for candidates
and evaluation results.

Significant architecture decisions are recorded in [ADRs](adr/README.md).

## Experimental Architecture

The technology evaluation currently investigates selective
integration of existing networking components.

The validated isolated configuration consists of:

- Native Linux applications and networking.
- A native Linux TAP interface.
- An unmodified gvforwarder.
- Hyper-V socket transport.
- Host-side VM identity validation.
- An isolated gVisor network stack.
- Internal network services.
- Destination-based TCP policy enforcement.

The experimental data path does not currently forward
traffic to external networks.

External connectivity must be evaluated separately
in an authorized environment and must respect existing
host and organizational security policies.

This configuration is an evaluation candidate,
not the selected production architecture.
