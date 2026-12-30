# Canonical Nix store cache

The Canonical Quality Gate uses
`nix-community/cache-nix-action` v7.0.2 to reuse the
Linux AMD64 Nix store.

## Cache identity

The cache key includes:

- Cache schema version.
- Runner operating system and architecture.
- Ubuntu runner family.
- Installed Nix version.
- Locked flake inputs and local Nix definitions.
- Guest forwarder patches.

Restoration uses an exact key without fallback.

Changes to Go source or Markdown documentation do not
independently invalidate the Nix store cache.

## Trust and lifecycle

Only trusted push and workflow dispatch runs on main
may populate the shared cache.

Pull request workflows may restore the matching cache
but cannot populate it.

Cache failures do not bypass or weaken verification.
Every canonical run executes all six quality gates.

The cache must not contain credentials, private network
configuration, or unsanitized native acceptance evidence.

The cache action archives the Nix store, not the workspace
artifact directories `dist/coverage` and `site` directly.
Nix `path:` inputs may nevertheless snapshot generated or
ignored checkout files into store source paths, which can
then be present in the store archive. The exact contribution
of such snapshots has not been isolated. Keep CI workspaces
free of credentials, private network configuration, and
unsanitized native acceptance evidence. The CI outputs here
are generated from the clean repository checkout.

## Development source boundaries

Canonical documentation verification uses Git-scoped flake
references rather than explicit whole-workspace path inputs.

Independent infrastructure regressions verify that modified
tracked files are included while ignored and untracked
local artifacts are excluded from Git flake source snapshots.

Keep credentials and private evidence outside tracked source
inputs. Do not use whole-workspace path inputs as a fallback
for missing Git-scoped source files.

The local development commands `just nix-store-preview` and
`just nix-store-clean` support targeted maintenance of
unreferenced hyperv-connect source snapshots.

Maintenance is explicitly invoked and does not replace
canonical qualification or modify the hosted CI cache policy.

## Scope

Caching is restricted to the canonical Linux AMD64 job.

Native platform verification, guest integration checks,
and weekly vulnerability verification remain independent
of the canonical cache.

No automatic cache purging or Nix garbage collection
is configured.

Coverage and documentation artifacts are regenerated and
verified on every canonical run; restoring the Nix cache
does not restore or stand in for those qualification results.

## Local qualification result cache

Local development supports an independent, opt-in cache for
successful execution of the canonical Go test quality gate.

Use `just qualification-final-cached EVIDENCE` or
`just verify-all-cached` to explicitly enable local reuse.
Use `just verify-tests-cached require-hit` to verify an
existing cached result without executing tests on a miss.

The cache checks source and fixture identities, effective
Go and compiler settings, platform identity, relevant
environment settings, and existing coverage artifacts.

Unqualified external inputs or invalid evidence cause
cache bypass or a new test execution. Cache hits are
explicitly identified in canonical qualification evidence.

The local result cache is configured in
`qualification-cache.toml` and stored within `.git/`.
It is not shared with hosted CI and is not included in
the Nix store cache.

See the [self-contained qualification cache module](../tools/qualification_cache/README.md)
for its architecture, configuration and cache granularity.

The local cache cannot replace native system acceptance,
security analysis, or independently executed qualification
regressions. A fresh qualification remains available.

## First trusted-main qualification

The first trusted-main population completed in workflow
[`50671966306`](https://github.com/DaniDeer/hyperv-connect/actions/runs/50671966306)
on commit `5bbd98edb68cf267122ee09462c7d85f754188f3` and tree
`363108d509fd52ae2be09c92c0ae95ec172589fc`.

| Observation | Result |
| --- | --- |
| Runner | Ubuntu 24.04, Linux AMD64 |
| Nix | 2.36.0 |
| Cache key | `nix-devshell-v1-Linux-X64-ubuntu-24.04-2.36.0-49bfd1c7f99687a2974b4468d127f1d9dc6d5cbd734faa1793535cc1283eec5f` |
| Restore | Cold miss |
| Nix store NAR size before save | 5,544,396,672 bytes |
| Compressed archive upload | 1,684,179,237 bytes |
| Canonical gates | All six passed in 618 seconds |

The action reported a successful first cache save. A later
pull-request run, workflow
[`50674127631`](https://github.com/DaniDeer/hyperv-connect/actions/runs/50674127631),
found and restored the exact key with `save: false`; all six
canonical gates passed in 285 seconds. The cold main run
reported 618 seconds for the same gate script, but those
revisions were not a controlled performance comparison, so
the difference cannot be attributed solely to cache restore.
These measurements do not identify how much archive size
comes from toolchain paths versus Nix source snapshots, and
do not establish that the cache contains every generated
workspace artifact.

Cache behavior is an infrastructure performance concern.
It is not a substitute for application qualification.
