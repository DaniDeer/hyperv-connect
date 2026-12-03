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
| [Controlled Connectivity](controlled-connectivity/README.md) | Local TCP policy enforcement validated |

## Controlled Connectivity Progress

| Stage | Status |
| --- | --- |
| TCP policy auditing | 6/6 manual tests passed |
| Isolated TCP policy enforcement | 9/9 manual tests passed |
| Authorized host-side TCP relay | Pending |
| Session lifecycle and resource limits | Partially validated |
| Bounded graceful TCP shutdown | Validated |
| Production lifecycle integration | Pending |

## Evaluation Boundaries

Experimental validation does not imply production readiness.

External network connectivity, organizational policy compliance,
multi-VM isolation, and automatic recovery remain subject to
further evaluation.

See the [technology evaluation](../docs/evaluation.md) and
[roadmap](../docs/roadmap.md) for overall project progress.

Only source code and sanitized results are committed.
Generated binaries and environment-specific data are excluded.
