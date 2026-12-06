# Experiments

This directory contains reproducible experiments used to evaluate
technologies and validate architectural assumptions.

Each experiment documents its objective, implementation, test
procedure, observed results, and limitations.

Experiments are independent of production code and maintain their
own dependencies.

## Available Experiments

| Experiment | Status |
| --- | --- |
| [Hyper-V Socket Transport](hvsock-transport/README.md) | Transport validated |
| [Native TAP Networking](tap-networking/README.md) | Isolated TAP networking validated |
| [Virtual Networking](virtual-networking/README.md) | Isolated network services validated |
| [Controlled Connectivity](controlled-connectivity/README.md) | Authorized external IPv4 TCP and native host DNS validated |

## Controlled Connectivity Progress

| Stage | Status |
| --- | --- |
| TCP policy auditing | Validated |
| Isolated TCP policy enforcement | Validated |
| Session lifecycle and resource limits | Partially validated |
| Bounded graceful TCP shutdown | Validated |
| Native TCP streaming relay | Validated |
| Independent VM runtime lifecycle | Validated within the tested scope |
| Runtime lifecycle hardening | Partially validated |
| Authorized external TCP forwarding | Validated |
| Declarative VM policy assignments | Validated |
| Automatic guest IPv4 configuration | Validated |
| Native host address resolution | Validated |
| External UDP forwarding | Pending |
| Automated regression workflow | Implemented, CI execution pending |
| Reusable Hyper-V acceptance suite | Validated within the tested scope |
| Production lifecycle integration | Pending |

## Application Compatibility

Stage 9 evaluated real developer application workflows
using the existing controlled connectivity implementation.

The following capabilities were successfully validated:

- Authorized application proxy connectivity.
- HTTP, HTTPS CONNECT, TLS 1.3, and HTTP/2.
- Git repository access and cloning.
- Reproducible Nix development environments.
- Nix package and binary cache access.
- Go module retrieval and integrity verification.
- Go development and internal package testing.
- Container registry access and OCI image retrieval.

The existing generic TCP networking architecture
supported these workloads without additional
application-specific networking code.

Detailed results are available in the
[application compatibility baseline](controlled-connectivity/APPLICATION-COMPATIBILITY.md).

The next development priority is declarative platform
and lifecycle integration.

## Compatibility and Regression Testing

The controlled connectivity experiment maintains automated Go
regression tests and reusable host and guest acceptance scripts.

The [compatibility baseline](controlled-connectivity/tests/acceptance/COMPATIBILITY.md)
records the validated operating systems, dependencies, and
acceptance results.

Automated component and integration tests complement, but do
not replace, acceptance testing in a real Hyper-V environment.

## Evaluation Boundaries

Experimental validation does not imply production readiness.

Authorized external IPv4 TCP connectivity and native host
address resolution have been demonstrated in a controlled
Hyper-V environment.

External UDP forwarding, broader DNS protocol support, IPv6
forwarding, concurrent multi-VM isolation, recovery across
operating system and network changes, and organizational
policy compliance remain subject to further evaluation.

See the [technology evaluation](../docs/evaluation.md) and
[roadmap](../docs/roadmap.md) for overall project progress.

Only source code and sanitized results are committed.
Generated binaries and environment-specific data are excluded.
