# ADR 0003 – Native Host Address Resolution

## Status

Accepted for the experimental implementation

## Date

2026-12-05

## Context

Linux guest applications require reliable name resolution
across different Windows host network environments.

Host resolver configuration may depend on Ethernet, Wi-Fi,
VPN connectivity, internal DNS infrastructure, and
network-specific resolver settings.

Duplicating the Windows resolver configuration inside
hyperv-connect would introduce additional configuration
and maintenance requirements.

An earlier custom DNS transport proof of concept was removed
because it did not provide the desired native resolver
integration.

Transparent external DNS forwarding remains a possible
complementary capability but requires external transport
support and appropriate resolver configuration.

## Considered Alternatives

- Hardcoded DNS servers.
- Explicitly configured external DNS servers.
- Custom recursive DNS resolution.
- Transparent DNS message forwarding.
- Native host address resolution through a guest-facing
  DNS service.

## Decision

Provide native host address resolution through a DNS service
inside the guest-facing virtual network.

Use the native operating system resolver rather than
reimplementing host DNS routing or server selection.

The service supports:

- Local gateway address records.
- Guest DNS requests over UDP and TCP.
- Native IPv4 and IPv6 address lookup interfaces.
- Per-profile native resolver activation.
- Bounded concurrent lookups.
- Lookup deadlines and context cancellation.
- UDP response truncation.
- EDNS0 response size handling.

Use established DNS message processing components.

Do not require hardcoded DNS servers or duplicate the
Windows resolver configuration.

The native resolver interface remains independent of the
guest DNS transport.

## Consequences

- Guest applications can use their standard DNS resolver.
- Host-specific resolver configuration remains managed
  by the operating system.
- Native address resolution does not require external UDP
  forwarding from the guest.
- The DNS service remains independent of TCP forwarding
  policies and transport implementation.

The implementation is an address-resolution gateway rather
than a complete recursive DNS server or transparent DNS
message forwarder.

The native address lookup interface does not expose all
original DNS message information.

Current limitations include:

- Synthesized DNS record TTL values.
- Limited supported record types.
- Incomplete distinction between NXDOMAIN and NODATA.
- No comprehensive DNSSEC validation support.

Broader record support, split DNS behavior, native positive
AAAA resolution, and recovery after resolver configuration
changes require additional evaluation.

Transparent DNS forwarding may be evaluated separately
where required.

## Validation

Native IPv4 address resolution has been validated in a
real Hyper-V environment over guest DNS UDP and TCP.

IPv6 lookup behavior, cancellation, concurrency limits,
response truncation, and EDNS0 handling have been validated
through automated component tests.

## References

- [Requirements](../requirements.md)
- [Architecture](../architecture.md)
- [Technology Evaluation](../evaluation.md)
