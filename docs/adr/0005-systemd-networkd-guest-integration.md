# ADR 0005 – systemd-networkd Guest Integration

## Status

Accepted

## Date

2026-12-06

## Context

The controlled connectivity experiment successfully
validated native Linux networking using a persistent
TAP interface and dhcpcd.

Stage 9 demonstrated compatibility with representative
developer applications without requiring application-specific
networking implementations.

Stage 10 introduces declarative guest configuration
and managed service lifecycle integration.

NixOS is the initial distribution integration target.
The core networking implementation must remain
distribution-independent.

The guest integration requires:

- Declarative virtual network interface creation.
- Configurable interface identity and properties.
- Native DHCP configuration.
- Native DNS integration.
- Predictable service lifecycle management.
- Independent guest boot and shutdown.
- Automatic connection recovery.
- Compatibility with future virtual networking topologies.

## Considered Alternatives

### Scripted Networking with dhcpcd

The existing experimental integration uses native
Linux networking tools and dhcpcd.

Advantages:

- Successfully validated in a real Hyper-V environment.
- Simple DHCP-based network configuration.
- Minimal changes to the existing acceptance environment.

Disadvantages:

- Additional interface lifecycle coordination is required.
- Virtual network topology management requires
  separate configuration mechanisms.
- Less cohesive integration with the intended
  systemd-managed developer platform.

### systemd-networkd

systemd-networkd provides native declarative network
device and interface configuration.

Advantages:

- Declarative TAP and virtual network device management.
- Native DHCP client integration.
- Integration with systemd service lifecycle management.
- Compatibility with systemd-resolved.
- Support for bridges, VLANs, and virtual Ethernet devices.
- Reduced dependence on imperative interface setup scripts.

Disadvantages:

- Requires migration from the validated dhcpcd baseline.
- Requires new integrated runtime acceptance.
- Requires explicit coordination of interface ownership
  and service readiness.

### NetworkManager

NetworkManager provides comprehensive network management
for Linux desktop and workstation environments.

It remains a potential future integration target.

The initial declarative guest implementation does not
require its additional connection management functionality.

## Decision

Use systemd-networkd as the preferred networking backend
for the initial declarative NixOS guest integration.

Provide the integration as an opt-in, reusable NixOS
module exported by the hyperv-connect flake.

The module shall:

- Configure a persistent TAP interface declaratively.
- Expose configurable interface identity, MAC address,
  MTU, DHCP behavior, and route metric.
- Use native networkd DHCP configuration.
- Avoid blocking guest boot when the host is unavailable.
- Reject unsupported or conflicting backend configurations.
- Avoid modifying unrelated network interfaces.
- Avoid embedding application-specific proxy configuration.
- Preserve the distribution-independent networking core.

The consuming NixOS configuration remains responsible
for selecting and enabling the system networking backend.

Managed guest forwarder operation will use systemd.

The forwarder must not depend on network readiness
that can only be established after the forwarder
itself has started.

## Future Platform Integration

The selected networking backend supports future
declarative virtual networking requirements.

Potential platform use cases include:

- Isolated workload network namespaces.
- Virtual Ethernet connections.
- Declarative network bridges.
- Container network integration.
- Nix-based workload distribution.
- Registry-independent OCI runtime workflows.

These capabilities represent future platform integration
opportunities, not current hyperv-connect features.

Container isolation, packet filtering, workload
orchestration, and application distribution remain
separate responsibilities.

systemd-networkd does not replace container isolation
or firewall mechanisms.

## Consequences

The validated dhcpcd configuration remains available
as historical experimental acceptance evidence.

The initial NixOS module will not maintain parallel
implementations for multiple networking backends.

Additional distribution or backend integrations may
be introduced when supported by demonstrated
requirements.

The module must be validated through automated
configuration evaluation and real guest deployment.

Runtime validation must cover:

- Persistent TAP interface creation.
- Configured MAC address and MTU.
- Native DHCP lease acquisition.
- Default route and DNS configuration.
- Boot without an available host connection.
- Transport interruption and recovery.
- Guest operating system reboot.
- Managed service shutdown.

Existing host and organizational network controls
remain authoritative.

This decision does not establish production readiness
or completed runtime validation.
