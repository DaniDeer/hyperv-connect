# gvisor-tap-vsock patches

This directory contains temporary upstream patches
required by hyperv-connect.

## TAP persistence option

- Upstream: <https://github.com/containers/gvisor-tap-vsock>
- Validated version: v0.9.1
- Status: Nix package and runtime validated, upstream review pending
- Upstream issue: [#798](https://github.com/containers/gvisor-tap-vsock/issues/798)
- Upstream pull request: [#799](https://github.com/containers/gvisor-tap-vsock/pull/799)
- Upstream contribution date: 2026-12-03
- Upstream contribution commit: `902626cb`
- Validation date: 2026-12-03

### Problem

The gvforwarder `-preexisting` option skips interface
configuration but does not preserve TAP persistence.

The water library explicitly sets or clears the
TUNSETPERSIST flag when opening a TAP interface.

As gvforwarder does not configure the Persist option,
an existing persistent TAP interface becomes
non-persistent.

When the transport connection closes, the interface
can disappear together with its network configuration.

### Solution

Introduce an optional `-persist` CLI flag and pass
its value to water.PlatformSpecificParams.Persist.

The default remains false to preserve existing behavior.

### Runtime validation

Validated using a Linux guest and Windows Hyper-V host.

| Recovery property | Original | Patched |
| --- | --- | --- |
| Automatic transport reconnection | PASS | PASS |
| TAP persistence retained | FAIL | PASS |
| IPv4 configuration retained | FAIL | PASS |
| HTTP connectivity restored | FAIL | PASS |
| Manual network reconfiguration required | Yes | No |

The patched connector automatically restored
connectivity after a host process restart.

No guest connector restart or manual interface
configuration was required.

### Nix packaging

The patched connector is exposed as a flake package:

```sh
    nix build .#gvforwarder --no-update-lock-file
```

The package uses:

- Hash-pinned gvisor-tap-vsock v0.9.1 sources.
- Vendored upstream Go dependencies.
- Automatic patch application.
- CGO-disabled compilation.
- The existing locked Nixpkgs revision.

The resulting Linux AMD64 binary was successfully built
and validated under Hyper-V on 2026-12-03.

The Nix-built connector retained TAP persistence and IPv4
configuration across a Windows host process restart.

Internal HTTP connectivity was restored automatically.

Independent bit-for-bit build reproducibility has not
been evaluated.

### Package validation

| Test | Result |
| --- | --- |
| Nix build | PASS |
| Automatic patch application | PASS |
| Version output | v0.9.1 |
| Persistence option available | PASS |
| Initial HTTP connectivity | PASS |
| Automatic transport reconnection | PASS |
| TAP persistence retained | PASS |
| IPv4 configuration retained | PASS |
| HTTP recovery after host process restart | PASS |

Validated Linux AMD64 binary SHA256:

```text
  0770e3d117e8436617556a95193434e27958b8cd3fab18cb8297a3bea4c42235
```

### Scope

The patch does not change the transport protocol,
destination policy, or external network access.

Recovery across operating system restarts requires
separate declarative interface and service configuration.

### Upstream strategy

The TAP persistence fix has been submitted upstream:

- [Issue #798](https://github.com/containers/gvisor-tap-vsock/issues/798)
- [Pull request #799](https://github.com/containers/gvisor-tap-vsock/pull/799)

The patch applies cleanly to upstream main at commit
`3711fba6d1383bfb3be5d600ae17ea9cd3ffd31b`.

Compilation and CLI verification passed against this revision.

The local patch remains necessary until the upstream change
is accepted and included in a suitable release.

Remove the local patch after upgrading to a validated
upstream release containing the fix.

### Developer Platform integration

The Developer Platform NixOS configuration will
declaratively manage:

- Persistent TAP interface creation.
- Interface addressing, MAC address, and MTU.
- gvforwarder systemd service configuration.
- Connector startup and recovery lifecycle.

Experimental network addresses are not production
configuration requirements.
