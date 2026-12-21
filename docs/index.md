# hyperv-connect

Lightweight, transparent networking and host-guest connectivity
for Hyper-V Linux virtual machines.

## Project Status

**Maintained, qualified single-VM baseline; no versioned release has been published.**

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

The project transition and observability integration are merged
on `main`. Native Windows and Hyper-V acceptance was recorded
at `c42c3edc0faf447943ab0bbb5146a286b60b7885` (tree
`cc4802d7527fe02c30c690420457b97c41d1e605`), with 45 passed,
0 failed, and 8 contract-defined skips. The merged-main workflow
`50671966306` passed the canonical, native Linux ARM64, native
Windows AMD64, and Nix integration jobs, then deployed Pages.

This is a qualified baseline for its documented acceptance scope,
not a claim of universal production readiness. Broader DNS,
managed host operation, multi-VM, IPv6, and platform workload
qualification remain open.

## Current Development Priorities

- Complete declarative enterprise DNS integration.
- Complete managed host operational qualification.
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
