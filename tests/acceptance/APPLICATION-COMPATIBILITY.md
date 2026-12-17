# Application Compatibility Baseline

## Scope

Stage 9 evaluates representative developer applications
using the existing controlled connectivity implementation
in a real Hyper-V environment.

The objective is to validate application compatibility
before introducing additional networking functionality.

All external connectivity tests use authorized destinations
and preserve existing authentication and network policies.

## Validation Baseline

| Property | Value |
| --- | --- |
| Validation date | 2026-12-06 |
| Branch | `research/networking-evaluation` |
| Source revision | `46a8a7605a6f72c26544c229198ff03d3a4ba810` |
| Startup workflow CI run | 47640462644 |
| Host operating system | Windows 11 |
| Guest operating system | NixOS 26.05 |
| Guest architecture | x86_64-linux |
| Nix version | 2.34.9 |
| Go version | 1.26.11 |
| Git version | 2.54.0 |
| CNTLM version | 0.92.3 |
| curl version | 8.23.0 |
| Skopeo version | 1.22.2 |

The previously accepted networking implementation was
used without additional networking code changes.

## Runtime Startup

Reusable host and guest startup scripts were validated
before application acceptance.

Twelve practical startup checks passed within the defined
acceptance scope.

The validated workflow includes:

- Host configuration and binary validation.
- Guest forwarder binary validation.
- Persistent TAP interface preparation.
- Duplicate runtime startup prevention.
- Authorized VM transport establishment.
- Native DHCP address configuration.
- Gateway readiness verification.
- Controlled guest shutdown.
- Controlled host shutdown in listener state.
- Scripted runtime restart.

The startup scripts remain experimental integration tools.

Host wrapper shutdown during an active VM connection,
scripted startup after operating system reboots, and forced
termination paths require additional validation.

## Application Connectivity Architecture

The evaluated application connectivity path consists of:

1. Native Linux developer applications.
2. An existing guest-local authentication proxy.
3. Native guest IPv4 networking.
4. Persistent TAP Ethernet transport.
5. Hyper-V socket communication.
6. Declarative destination-based TCP policy enforcement.
7. Native host TCP connection establishment.
8. An authorized upstream proxy.
9. External application services.

The host connector does not implement application-specific
authentication, HTTP proxy protocols, TLS termination,
Git protocols, package management, or container registries.

Existing authentication and organizational network controls
remain authoritative.

## Acceptance Results

| ID | Capability | Result |
| --- | --- | --- |
| APP-01 | Local CNTLM connectivity | PASS |
| APP-02 | Authorized upstream proxy access | PASS |
| APP-03 | HTTP/1.1 application request | PASS |
| APP-04 | HTTPS CONNECT tunnel | PASS |
| APP-05 | TLS 1.3 negotiation | PASS |
| APP-06 | TLS certificate verification | PASS |
| APP-07 | HTTP/2 application response | PASS |
| APP-08 | Git package provisioning | PASS |
| APP-09 | Git remote discovery | PASS |
| APP-10 | Git repository cloning | PASS |
| APP-11 | Nix flake retrieval and evaluation | PASS |
| APP-12 | Nix binary cache access | PASS |
| APP-13 | Nix package provisioning | PASS |
| APP-14 | Repository-pinned Nix development environment | PASS |
| APP-15 | Exact Go toolchain provisioning | PASS |
| APP-16 | Go module retrieval | PASS |
| APP-17 | Go module integrity verification | PASS |
| APP-18 | Go internal package tests | PASS |
| APP-19 | Skopeo package provisioning | PASS |
| APP-20 | Container registry access | PASS |
| APP-21 | Image manifest retrieval | PASS |
| APP-22 | OCI image layer retrieval | PASS |
| APP-23 | Local OCI image inspection | PASS |

These identifiers represent manually consolidated
application acceptance results.

They are not an automated TAP report and must not be
combined with historical regression test totals.

## HTTP and HTTPS

The guest-local CNTLM service successfully communicated
with its configured authorized upstream proxy.

Both HTTP and HTTPS requests returned successful
application responses.

Validated protocol properties:

- HTTP/1.1 response status 200.
- HTTP CONNECT response status 200.
- TLS 1.3.
- TLS_AES_256_GCM_SHA384.
- X25519MLKEM768 key exchange.
- Successful certificate chain verification.
- Successful hostname verification.
- HTTP/2 response status 200.

No TLS verification overrides were required.

The host runtime recorded successful policy authorization,
external TCP connection establishment, bidirectional
payload transfer, and error-free relay completion.

| Request | Guest to external | External to guest |
| --- | --- | --- |
| HTTP | 222 bytes | 909 bytes |
| HTTPS | 2127 bytes | 6537 bytes |

Both relays completed without transfer or context errors.

The specific upstream authentication exchange was not
independently inspected.

## Concurrent Application Traffic

During Nix application provisioning, three simultaneous
external TCP sessions were observed.

| Session | Guest to external | External to guest |
| --- | --- | --- |
| 1 | 2192 bytes | 6859 bytes |
| 2 | 2127 bytes | 8323 bytes |
| 3 | 2402 bytes | 52281719 bytes |

All three sessions completed without relay errors.

The largest observed individual external transfer
exceeded 50 MB.

The exact application payload of each individual relay
was not independently identified.

These observations are compatibility evidence, not
throughput or sustained load benchmarks.

## Git Developer Workflows

Git 2.54.0 was provisioned temporarily using Nix.

The following operations completed successfully:

- HTTPS remote repository discovery.
- Remote HEAD and branch reference retrieval.
- Single-branch repository cloning.
- Git object transfer and delta resolution.
- Verification of the expected repository revision.
- Clean working tree verification.

The evaluated repository was hyperv-connect itself.

| Property | Observed value |
| --- | --- |
| Received objects | 433 |
| Resolved deltas | 196 |
| Received pack size | 237.14 KiB |
| Observed receive rate | 2.76 MiB/s |

The observed receive rate is not a controlled benchmark.

Authenticated Git operations, repository writes, SSH
transport, and credential helper integration were not
evaluated.

## Nix Developer Workflows

Nix package provisioning initially exposed missing guest
system integration requirements.

### Experimental Features

The guest did not have the required flake functionality
enabled.

The following features were enabled for individual
acceptance commands:

- `nix-command`
- `flakes`

No permanent system configuration change was required
during acceptance.

### Nix Daemon Proxy Configuration

Proxy variables in the interactive shell were insufficient
for all Nix download operations.

Initial binary cache and source download requests failed
with hostname resolution errors.

A temporary systemd service override provided the local
authentication proxy environment to the Nix daemon.

After applying this override, package provisioning
completed successfully.

The override was created under `/run/systemd/system/`
and is not persistent across operating system reboots.

Declarative NixOS integration must provide the appropriate
system and Nix daemon proxy environments.

### Local Builds

Binary cache-only package provisioning was validated
using `max-jobs = 0`.

However, this setting prevented `nix develop` from
constructing its project-specific shell environment.

Allowing local builds resolved the problem.

The developer platform must retain local build capability.

### Pinned Development Environment

The stable Nixpkgs branch provided Go 1.26.10, while
the evaluated project required Go 1.26.11.

The repository-pinned development environment resolved
this toolchain mismatch without modifying project files
or dependency versions.

The following Nix workflows were validated:

- Flake retrieval.
- Flake evaluation.
- Binary cache access.
- Package provisioning.
- Temporary application environments.
- Repository-pinned development environments.
- Local development environment construction.

## Go Developer Workflows

The evaluated project was cloned into the NixOS guest.

Its existing pinned Nix development environment provided
Go 1.26.11 with `GOTOOLCHAIN=local`.

The following commands completed successfully:

```sh
go mod download -x
go mod verify
go test ./internal/...
```

Go module metadata and archives were retrieved through
the authorized application proxy path.

Module integrity verification returned:

```text
all modules verified
```

All nine internal Go test packages passed.

| Package | Result |
| --- | --- |
| config | PASS |
| dnsproxy | PASS |
| echo | PASS |
| externalrelay | PASS |
| lifecycle | PASS |
| policy | PASS |
| relay | PASS |
| session | PASS |
| transport | PASS |

This validates a representative Linux development workflow
inside the guest.

It does not replace Windows-specific host regression
testing or establish production readiness.

## Container Registry Workflows

Skopeo 1.22.2 was provisioned temporarily through Nix.

The evaluated public container image was Alpine Linux
from Docker Hub.

Registry metadata retrieval completed successfully.

Image retrieval initially failed because the guest
did not provide a container image trust policy.

A temporary repository-scoped test policy was used.
The policy rejected other image sources by default.

Additional publisher signature verification was not
required for the selected test repository.

HTTPS certificate verification remained enabled.

The image was retrieved using the digest returned
by the preceding registry inspection.

| Property | Observed value |
| --- | --- |
| Image architecture | amd64 |
| Image operating system | linux |
| Image layers | 1 |
| Layer size | 3870084 bytes |
| Local storage | Approximately 3.8 MiB |

Remote reference digest:

```text
sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
```

Local OCI manifest digest:

```text
sha256:9a02d613f3a6d99870f9a9dd74a8cd2fe7cd1e61ff8d0b44381464e26b8b8d0d
```

Validated image layer digest:

```text
sha256:916b0eb93fdee80c2fba4dbe91e5d1bec47c7d8424a3a15ad7f7526b3032a30b
```

The locally inspected layer digest matched the
previously retrieved registry layer metadata.

The difference between the remote reference digest
and local manifest digest is consistent with platform
selection or manifest conversion.

The exact cause of the manifest digest difference
was not independently inspected.

Digest equality at the manifest level was not required
for this acceptance test.

No Docker daemon or running container was required.

The temporary test trust policy is not a production
security configuration.

## Declarative Platform Integration Requirements

The application evaluation identified guest integration
requirements that belong to the developer platform rather
than the networking data path.

| Component | Integration requirement |
| --- | --- |
| TAP | Declarative persistent interface |
| Guest forwarder | Managed systemd service |
| DHCP | Native guest network configuration |
| Proxy | Managed authorized proxy integration |
| System environment | Declarative proxy variables |
| Nix daemon | Effective service proxy environment |
| Nix features | Nix command and flakes |
| Nix builds | Local build capability |
| Toolchains | Repository-pinned versions |
| Container tooling | Declarative provisioning |
| Container security | Explicit image trust policy |
| Service lifecycle | Dependencies and readiness |
| Recovery | Managed automatic reconnection |

### NixOS Proxy Integration

The declarative NixOS integration should evaluate the
following native configuration options:

- `networking.proxy.default`
- `networking.proxy.noProxy`
- `nix.settings.experimental-features`

The configured proxy must reference the authorized
guest-local proxy service.

The following configuration illustrates the intended
integration using a local CNTLM service:

```nix
{
  networking.proxy = {
    default = "http://127.0.0.1:3128";
    noProxy = "localhost,127.0.0.1,::1";
  };

  nix.settings.experimental-features = [
    "nix-command"
    "flakes"
  ];
}
```

This configuration is an integration candidate and
has not yet been validated as a complete declarative
NixOS deployment.

Local communication must be excluded from proxy use.

The effective Nix daemon environment must be validated
after deployment.

Service readiness and startup dependencies must ensure
that network-dependent package operations can access
the configured proxy.

The temporary runtime override used during Stage 9
must be replaced by persistent declarative configuration.

Existing authentication and secret management must
be preserved.

Application credentials must remain outside
hyperv-connect.

### Nix Build Integration

The platform must support both binary cache-based
package provisioning and local development builds.

The `max-jobs = 0` setting may be used for individual
cache-only acceptance scenarios but must not be
configured globally as a platform default.

Repository-pinned development environments must remain
the authoritative source of project-specific toolchain
versions.

### Container Trust Integration

Container tooling requires an explicit image trust policy.

The platform must define appropriate registry trust
requirements without adopting the temporary acceptance
policy as a production default.

Container runtime proxy settings and container network
connectivity require separate validation.

### Managed Service Integration

Guest networking and application proxy services must
be integrated into the declarative system lifecycle.

The integration must address:

- Persistent TAP interface identity and configuration.
- Managed guest forwarder startup and shutdown.
- Native DHCP configuration.
- Transport and network readiness detection.
- Proxy service availability.
- Service ordering and dependencies.
- Automatic connection recovery.
- Controlled system shutdown.
- Configuration persistence across guest reboots.
- Compatibility with offline system provisioning.

The complete integration will be evaluated during
Stage 10.

## Evaluation Boundaries

The following capabilities were not established by
Stage 9:

- Production installation and service management.
- Automatic recovery across operating system reboots.
- Sustained throughput and resource benchmarks.
- Simultaneous multi-VM application operation.
- External UDP forwarding.
- QUIC and HTTP/3 connectivity.
- External IPv6 forwarding.
- Docker daemon proxy integration.
- Running container network connectivity.
- Authenticated Git write operations.
- Container publisher signature verification.
- Automated application compatibility regression testing.
- General organizational policy compliance.

Application acceptance results apply only to the tested
configuration and authorized environment.

## Evidence Handling

Environment-specific configuration, VM identifiers,
upstream proxy addresses, authentication credentials,
internal service names, and raw operational logs must
remain outside the public repository.

Public compatibility evidence records sanitized
technical observations and validated capabilities.

## Conclusion

The existing generic TCP networking implementation
successfully supported the evaluated developer
application workflows.

No application-specific networking implementation or
additional networking code change was required.

The identified compatibility gaps were resolved through
guest application and operating system configuration.

Stage 9 is complete within its defined experimental
scope.

The next development priority is declarative platform
and lifecycle integration.
