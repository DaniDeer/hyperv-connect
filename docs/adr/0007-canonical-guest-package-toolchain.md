# ADR 0007: Canonical Guest Package Toolchain

## Status

Accepted.

## Context

Hyper-V Connect provides a packaged guest forwarder and
a reusable NixOS guest integration module.

The development environment uses a temporarily pinned
Go security toolchain because the regular Nixpkgs input
does not yet provide the required corrected compiler.

The previous package architecture selected the Go build
toolchain from the regular or consuming Nixpkgs package set.

Consequently, the development environment used Go 1.26.11
while the packaged guest forwarder used Go 1.26.10.

Both the upstream package and the downstream developer
platform initially resolved to the same older build
derivation.

Development toolchain validation alone therefore did not
establish the compiler version of the distributed binary.

## Decision

Hyper-V Connect owns the default build toolchain of its
canonical guest forwarder package.

A shared package factory constructs the forwarder using
the versioned Go builder from the existing pinned
security input.

The public flake package export provides the canonical
guest forwarder package.

The exported NixOS module selects this package by default
for the corresponding supported system architecture.

Explicit consumer package overrides remain supported
through the public module package option.

Automated integration checks consume the public package
and module interfaces.

The development toolchain and expected embedded binary
compiler version are derived from the same pinned
Go security input.

The temporary security input remains in place until the
regular Nixpkgs input provides an appropriate corrected
toolchain.

## Alternatives Considered

### Update the entire Nixpkgs dependency

This would introduce a broader dependency change without
providing the required compiler at the time of evaluation.

### Require downstream compiler overrides

This would distribute upstream security maintenance
responsibilities across consuming platforms and could
produce inconsistent package variants.

### Retain separate development and package toolchains

This would preserve the identified compiler inconsistency
and weaken the relationship between development security
validation and distributed artifacts.

## Consequences

- Package consumers receive a consistent default
  forwarder build for each supported system.
- Consuming platforms do not need to reproduce the
  upstream compiler selection logic.
- Explicit package overrides remain available.
- Compiler updates may change package and downstream
  system derivations.
- The temporary security input introduces an additional
  pinned dependency that must be maintained.
- Compatibility between the selected Nixpkgs inputs
  must be validated during dependency maintenance.
- The canonical package does not establish support for
  arbitrary cross-compilation targets.

## Validation

The canonical guest forwarder was built successfully
on x86_64-linux.

The resulting binary contains Go 1.26.11.

The public package and NixOS module resolve to the same
package derivation.

Automated regression coverage includes package identity,
customized module configuration, explicit package
overrides, and embedded compiler version validation.

The binary vulnerability assessment reported no known
vulnerabilities at the time of validation.

Downstream platform integration and real Hyper-V runtime
acceptance remain separate validation requirements.

## Security Boundaries

Canonical package selection does not replace dependency
vulnerability assessment.

Explicit package overrides remain the responsibility
of the consumer.

The package toolchain correction does not resolve
unrelated host-side dependency findings.

## Related Decisions

- [Reuse Existing Networking Components](0001-reuse-existing-networking-components.md)
- [Systemd-networkd Guest Integration](0005-systemd-networkd-guest-integration.md)
- [Managed Guest Forwarder Lifecycle](0006-managed-guest-forwarder-lifecycle.md)
