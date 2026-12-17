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

Local Nix path inputs may snapshot generated or ignored
workspace files into the Nix store. Do not materialize
sensitive files in CI workspaces.

## Scope

Caching is restricted to the canonical Linux AMD64 job.

Native platform verification, guest integration checks,
and weekly vulnerability verification remain independent
of the canonical cache.

No automatic cache purging or Nix garbage collection
is configured.

Coverage and documentation artifacts are regenerated
and verified on every canonical run.

## Qualification

The following measurements are required to evaluate
cache effectiveness:

- Cold canonical workflow duration.
- First trusted-main cache population.
- Uploaded cache archive size.
- Exact-key restore duration.
- Warm canonical workflow duration.
- Successful execution of all quality gates on a cache hit.

Hosted cache qualification remains pending until
the corresponding workflow runs are available.

Cache behavior is an infrastructure performance concern.
It is not a substitute for application qualification.
