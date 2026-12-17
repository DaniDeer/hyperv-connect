# hyperv-connect

Lightweight, transparent networking and host-guest connectivity
for Hyper-V Linux virtual machines.

## Project Status

**Initial project baseline – under qualification.**

hyperv-connect provides policy-controlled networking
between Windows Hyper-V hosts and Linux guests.

The selected architecture combines Hyper-V socket transport,
existing userspace networking components, persistent TAP
integration, and native host network connectivity.

The current implementation supports isolated IPv4 networking,
TCP and UDP forwarding, DHCP, DNS, declarative network policies,
managed guest lifecycle, and local observability.

Native research acceptance has demonstrated external TCP
and UDP connectivity, protocol-specific policy enforcement,
UDP flow recovery, and controlled runtime shutdown.

The project is establishing its initial qualified baseline.
No production release is currently available.

## Current Development Priorities

- Complete project baseline qualification.
- Integrate the released go-logx logging library.
- Complete declarative enterprise DNS integration.
- Qualify managed runtime operation.
- Integrate with the NixOS Developer Platform.

Concurrent multi-VM operation, IPv6 forwarding,
and broader application compatibility remain subject
to subsequent implementation and qualification.

## Documentation

- [Requirements](requirements.md)
- [Architecture](architecture.md)
- [Technology Evaluation](evaluation.md)
- [Architecture Decision Records](adr/README.md)
- [Roadmap](roadmap.md)

## Development

The project uses Go, Nix, Dev Containers, and GitHub Codespaces.

Visit the [GitHub repository](https://github.com/DaniDeer/hyperv-connect)
for source code, contribution guidelines, and issue tracking.

## License

Apache License 2.0.
