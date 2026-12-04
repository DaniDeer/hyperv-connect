# hyperv-connect

Lightweight, transparent networking and host-guest connectivity
for Hyper-V Linux virtual machines.

## Project Status

**Early development – technology evaluation.**

The project aims to provide reliable, application-transparent
connectivity with minimal dependencies and administrative overhead.

The networking architecture has not yet been selected.
No production-ready implementation is currently available.

Experimental validation has demonstrated isolated networking,
bidirectional TCP streaming, automatic reconnection,
independent network runtimes, and controlled resource cleanup.

## Current Evaluation Priorities

The next architecture feasibility milestone focuses on:

- Authorized external TCP connectivity.
- Authorized external UDP connectivity.
- External DNS integration.
- QUIC and HTTP/3 compatibility.
- Preservation of host and organizational network policies.

External network forwarding remains disabled in the
controlled connectivity experiment.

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
