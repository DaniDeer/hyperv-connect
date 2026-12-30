# Architecture Decision Records

Significant architectural decisions are documented here.

Each ADR captures:

- Status
- Context
- Considered alternatives
- Decision
- Consequences

Use sequential filenames:

`0001-short-decision-title.md`

Keep records concise and focused on the decision.

## Status Definitions

| Status | Meaning |
| --- | --- |
| Proposed | Architecture or design candidate under evaluation |
| Accepted | Established project decision |
| Accepted for the experimental implementation | Decision applicable to the current experiment |
| Superseded | Replaced by a subsequent architecture decision |
| Rejected | Evaluated but not selected |

An accepted experimental decision does not establish
production readiness.

## Decisions

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-reuse-existing-networking-components.md) | Reuse existing networking components | Accepted |
| [0002](0002-declarative-network-policies.md) | Declarative network policies | Accepted for the experimental implementation |
| [0003](0003-native-host-address-resolution.md) | Native host address resolution | Accepted for the experimental implementation |
| [0004](0004-hyper-v-userspace-networking.md) | Hyper-V socket-based userspace networking | Proposed |
| [0005](0005-systemd-networkd-guest-integration.md) | systemd-networkd Guest Integration | Accepted for the initial NixOS integration |
| [0006](0006-managed-guest-forwarder-lifecycle.md) | Managed Guest Forwarder Lifecycle | Accepted for the initial NixOS integration |
| [0007](0007-canonical-guest-package-toolchain.md) | Canonical Guest Package Toolchain | Accepted |
| [0008](0008-shared-host-logging-lifecycle.md) | Shared Host Logging Lifecycle | Accepted |
| [0009](0009-runtime-lifecycle-accounting.md) | Runtime Lifecycle Accounting | Accepted |
| [0010](0010-runtime-resource-capacity.md) | Runtime Resource Capacity | Accepted |
| [0011](0011-native-acceptance-cli.md) | Native Acceptance CLI | Accepted |
| [0012](0012-declarative-acceptance-framework.md) | Declarative Acceptance Framework | Accepted |

The final production architecture selection remains subject
to the documented technology evaluation.
