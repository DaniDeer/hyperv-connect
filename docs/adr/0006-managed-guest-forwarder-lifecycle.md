# ADR 0006 – Managed Guest Forwarder Lifecycle

## Status

Accepted

## Date

2026-12-07

## Context

[ADR 0005](0005-systemd-networkd-guest-integration.md)
established systemd-networkd as the preferred networking
backend for the initial declarative NixOS guest integration.

Stage 10.1 successfully validated persistent TAP provisioning,
native DHCP, routing, DNS configuration, and network
configuration recovery following carrier changes.

Guest forwarder startup and termination remained manual.

Stage 10.2 introduces declarative process management without
duplicating the responsibilities of the operating system
networking backend.

The managed guest integration requires:

- Automatic guest forwarder startup.
- Independent guest boot when the host is unavailable.
- Validation of declaratively provisioned TAP properties.
- Automatic recovery following process termination.
- Controlled service shutdown.
- Preservation of persistent network resources.
- Compatibility with existing manual forwarder operation.
- Minimal additional runtime dependencies.

## Considered Alternatives

### Imperative Startup Scripts

The existing experimental acceptance scripts coordinate
TAP preparation, forwarder startup, DHCP configuration,
connectivity checks, and process termination.

Advantages:

- Successfully validated in the experimental environment.
- Explicit control over startup and shutdown operations.
- Useful for reproducible manual acceptance procedures.

Disadvantages:

- Duplicates responsibilities of native operating system
  networking components.
- Requires additional process lifecycle coordination.
- Introduces imperative network configuration.
- Requires explicit integration with the service manager.

The existing scripts remain available as historical
experimental acceptance procedures.

### Custom Process Supervisor

A dedicated supervisor could manage transport availability,
forwarder processes, interface readiness, and recovery.

Advantages:

- Complete control over lifecycle behavior.
- Potential portability across different service managers.

Disadvantages:

- Duplicates established operating system functionality.
- Introduces additional concurrency and resource management.
- Increases implementation and maintenance complexity.
- Risks introducing competing recovery mechanisms.

A custom supervisor is not justified by the current
integration requirements.

### Native systemd Service

systemd provides native process supervision, dependency
management, restart policies, and controlled termination.

Advantages:

- Declarative integration with the existing NixOS module.
- Native process and control group management.
- Configurable startup and shutdown timeouts.
- Automatic process restart.
- Integration with the existing networking backend.
- No additional long-running supervisor process.

Disadvantages:

- Requires coordination with networkd interface provisioning.
- Service activation does not imply network connectivity.
- Transport-specific failures remain the responsibility
  of the guest forwarder.
- Requires integrated runtime acceptance.

## Decision

Use an optional native systemd service for managed guest
forwarder operation.

The service is exposed through the existing NixOS module
and remains disabled by default.

Existing manual forwarder operation remains supported.

The distribution-independent networking core remains
unchanged.

### Responsibility Separation

systemd-networkd remains responsible for:

- Persistent TAP interface provisioning.
- Interface identity, MAC address, and MTU.
- Native DHCP configuration.
- Routing and DNS configuration.
- Network configuration changes following carrier loss
  and recovery.

The guest forwarder remains responsible for:

- Hyper-V socket transport establishment.
- Ethernet frame transfer.
- TAP attachment during transport operation.
- Existing transport reconnection behavior.

systemd remains responsible for:

- Managed process startup.
- Startup dependency ordering.
- Process supervision.
- Process restart following termination.
- Controlled service shutdown.

### TAP Readiness

A separately packaged, read-only readiness helper validates
the persistent TAP interface before forwarder startup.

The helper verifies:

- Interface availability.
- Ethernet interface type.
- TAP device type.
- Enabled persistence.
- Single-queue configuration.
- Expected owner and group.
- Expected MAC address.
- Expected MTU.
- Administrative UP state.

The helper does not create, delete, or configure network
interfaces.

Readiness does not depend on carrier, DHCP, routing,
DNS resolution, or host transport availability.

The production helper uses a fixed sysfs root established
at package construction time.

Isolated test packages may use simulated sysfs attributes
for automated regression validation.

### Managed Service Configuration

The service uses direct executable invocation rather
than an additional shell-based process supervisor.

The initial service configuration uses:

| Property | Configuration |
| --- | --- |
| Service name | `hyperv-connect.service` |
| Activation | Explicit opt-in |
| Service type | `exec` |
| Boot target | `multi-user.target` |
| Required dependency | `systemd-networkd.service` |
| Restart policy | `always` |
| Default restart delay | 5 seconds |
| Default TAP readiness timeout | 30 seconds |
| Startup timeout | TAP readiness timeout plus 5 seconds |
| Shutdown timeout | 10 seconds |
| Termination signal | `SIGTERM` |
| Kill mode | `control-group` |

The service does not depend on `network-online.target`.

The systemd start rate limit is disabled to permit
continued recovery attempts following repeated failures.

Restart attempts remain subject to a configurable delay.

The service does not explicitly remove or reconfigure
the persistent TAP interface during shutdown.

### Recovery Responsibilities

Transport recovery remains within the existing guest
forwarder implementation.

Process recovery is delegated to systemd.

Network configuration recovery remains delegated to
systemd-networkd.

The existing forwarder retries completed transport
failures after a one-second delay.

The initial managed integration does not introduce an
additional transport watchdog or connectivity-based
process restart mechanism.

A running service indicates process availability rather
than an established transport connection.

### Service Security

The initial managed service uses the existing root-owned
persistent TAP configuration.

The service runs with root user and group while restricting
its capability bounding set and ambient capabilities to
`CAP_NET_ADMIN`.

Additional privilege acquisition is restricted through
`NoNewPrivileges`.

Existing host authorization, network policies, and
organizational security controls remain authoritative.

### Instance Management

systemd prevents concurrent execution of the same
managed service unit.

The initial implementation does not introduce an
additional process locking mechanism.

Manual forwarder operation must not be used concurrently
with managed operation on the same TAP interface.

Single-queue TAP attachment exclusivity remains subject
to practical runtime validation.

## Consequences

The managed integration reduces the need for imperative
startup scripts and additional process supervision.

Existing declarative network configuration remains
independent of managed forwarder activation.

The implementation introduces no additional Go dependencies
and does not require changes to the pinned guest forwarder.

The readiness helper adds a small Nix-managed Bash
component using native Linux sysfs attributes.

Automated configuration evaluation and isolated helper
tests provide a reproducible regression baseline.

## Limitations and Required Validation

The readiness check establishes interface properties
at the time of service startup.

It does not guarantee that the interface remains present
or unchanged during subsequent transport reconnects.

The existing preconfigured TAP mode does not independently
guarantee attachment to an already existing interface.

The transport implementation does not configure an explicit
per-attempt connection timeout at its call site.

The current service configuration does not guarantee
bounded recovery from a transport operation that remains
blocked without terminating the process.

Practical runtime validation must establish:

- Correct interpretation of real kernel TAP attributes.
- Successful service execution with restricted capabilities.
- Automatic startup with an available host connector.
- Independent guest boot without an available host connector.
- Recovery when the host connector becomes available.
- Recovery following host process termination and restart.
- Recovery following unexpected guest process termination.
- Persistent TAP retention during service shutdown.
- Prevention of competing TAP attachments.
- Native DHCP, routing, and DNS recovery.
- Continued compatibility with the authentication proxy.
- Guest operating system reboot behavior.

This decision establishes the initial managed guest
integration architecture.

It does not establish completed Hyper-V runtime acceptance
or production readiness.
