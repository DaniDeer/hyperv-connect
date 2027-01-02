# Local Qualification Cache

The local qualification cache is an optional development
tool for reusing successful canonical Go test results
and independently qualified output-free gate results.

It does not replace the canonical quality gates and is not
required for hosted CI execution.

## Usage

Run commands within the pinned Nix development environment.

| Command | Purpose |
| --- | --- |
| `just test-dev` | Native Go package-cached development tests |
| `just test-dev PACKAGE` | Focused race-enabled development tests |
| `just verify-tests` | Fresh canonical test qualification |
| `just verify-tests-cached` | Reuse or execute the canonical test gate |
| `just verify-tests-cached require-hit` | Require an existing valid cached result |
| `just verify-all` | All declared fresh canonical quality gates |
| `just verify-all-cached` | All gates with optional local test result reuse |
| `just qualification-final EVIDENCE` | Fresh milestone qualification |
| `just qualification-final-cached EVIDENCE` | Milestone qualification with optional test result reuse |

The current repository profile enables only canonical
Go test result caching.

Generic gate caching is implemented and independently
qualified, but is not yet activated by the canonical
project execution plan.

## Architecture

The cache is an execution wrapper around independently
owned canonical gate scripts.

The canonical scripts do not import or invoke the local
qualification cache.

| Component | Responsibility |
| --- | --- |
| `config.py` | Unified cache profile and gate scope acquisition |
| `inputs.py` | Source, fixture and configuration identities |
| `runtime.py` | Effective runtime and toolchain identities |
| `storage.py` | Atomic storage and verified result acquisition |
| `execution.py` | Cache lookup, execution and invalidation |
| `gate.py` | Go test cache interface and evidence publication |
| `race_identity.py` | Native package build and execution identities |
| `race_keys.py` | Declared package key acquisition |
| `race_storage.py` | Verified package result storage |
| `race_runner.py` | Native race execution and qualified package reuse |
| `gate_inputs.py` | Conservative granular input fingerprints |
| `gate_runtime.py` | Qualified generic runtime identities |
| `gate_storage.py` | Atomic generic successful result storage |
| `gate_execution.py` | Generic cached gate execution |
| `generic_gate.py` | Generic canonical cache evidence rendering |
| `verify-all.sh` | Optional cached quality gate dispatcher |
| `tests/` | Independent module and integration regressions |

Shared technical primitives reside in
[development_support](../development_support/).

The canonical and locally cached gate dispatchers use the
same [quality gate orchestration](../../scripts/lib/quality-gates.sh).

The qualification runner verifies a shared evidence contract
without depending on internal cache storage.

The separate [qualification.toml](../../qualification.toml)
project profile controls whether cached milestone finalization
is available. The committed baseline determines this policy.

The cache profile controls result identity and storage.
It does not authorize cached milestone finalization by itself.

Fresh milestone finalization rejects cached qualification
evidence.

Generic cache authorization originates exclusively
from the baseline quality gate manifest. The qualification
runner must also enable cached milestone finalization.

See the independent
[qualification runner module](../qualification/README.md)
for the development milestone lifecycle and evidence
contracts.

## Configuration

Project-specific settings are declared in
[qualification-cache.toml](../../qualification-cache.toml).

| Field | Meaning |
| --- | --- |
| `schema_version` | Supported profile format version |
| `artifact_prefix` | Prefix of recognized project artifacts |
| `cache_directory` | Cache directory name within `.git/` |
| `coverage_directory` | Repository-relative coverage output directory |
| `blocked_environment_prefixes` | External execution environment prefixes that disable reuse |
| `retained_ignored_roots` | Explicit ignored artifact trees included in input identities |
| `distribution_roots` | Roots containing retained experiment distribution directories |

All fields declared by the selected schema are required. The research and distribution
root lists may be empty.

The profile is strictly validated and is part of the cache
input identity. Unknown fields, duplicate entries, unsafe
paths and unsupported versions are rejected.

The configured coverage directory must match the output
location used by the canonical test script. Configuring
the cache does not modify the behavior of that script.

A missing or invalid profile disables cache reuse and
successful result storage. Fresh execution remains available.

## Cache identity

The cache conservatively checks:

- Tracked and relevant untracked repository files.
- Source paths, contents and file permissions.
- Effective cache configuration.
- Test fixtures and retained research artifacts.
- Canonical test gate implementation.
- Effective Go and compiler configuration.
- Platform, environment and temporary filesystem identity.

An input identity change invalidates reuse.

Unknown ignored inputs, unsupported runtime settings,
external acceptance execution and unsafe file identities
cause cache bypass.

The input fingerprint schema is version 2. The independent
storage record schema is version 1.

## Evidence and storage

Only a successfully completed canonical test gate with
complete test evidence and valid coverage artifacts can
populate the cache.

The project cache directory is:

~~~text
.git/hvc-qualification-cache/tests/
~~~

Cache records contain the input identity, test log,
log digest and coverage artifact identities.

Coverage reports must still exist and match their previously
recorded identities. The cache does not restore missing
coverage files.

Failed, interrupted or incomplete test execution does not
establish a successful cached result.

Cache acquisition validates evidence before reuse.
Invalid storage entries are not accepted as successful
qualification evidence.

The cache is intended for a trusted, cooperatively operated
local development workspace. It is not a signed attestation,
remote build cache or substitute for hosted CI.

Do not commit, publish or transfer local qualification cache
records. No automatic cache eviction is configured.

## Cache granularity

The project uses complementary cache mechanisms.

| Layer | Reuse granularity |
| --- | --- |
| Nix store | Toolchain and build dependencies |
| Native Go module cache | Downloaded Go modules |
| Native Go build cache | Compiled package and build artifacts |
| Native Go test cache | Successful Go package test results |
| Local qualification cache | Complete canonical Go test gate result |
| Local race package cache | Independently qualified race package result |

The `test-dev` recipe enables the native Go package test
cache while retaining race detection.

The canonical test gate explicitly executes race-enabled
regressions with three repetitions and a separate coverage
execution. These explicit repetition parameters disable
native Go test result reuse.

RED, GREEN and Boundary phases execute their selected
regressions independently and do not consume cached
qualification results.

The local race package cache additionally reuses independently
qualified successful package executions. Coverage remains a
fresh aggregate execution on a complete test gate cache miss.
Fresh canonical qualification never consumes package cache
results.

## Evaluation

The local cache evaluation demonstrated the following
complete qualification durations:

| Execution | Duration |
| --- | ---: |
| Cache miss | 425 seconds |
| Valid cache hit | 145 seconds |
| Saved execution time | 280 seconds |

The observed reduction was approximately 66 percent.
These are development measurements, not guaranteed runtimes.

The native package cache evaluation identified 33 local Go
packages, including 32 packages with tests.

The estimated import-graph impact of representative production
package changes ranged from two to nine tested packages.
Dynamic inputs and platform-specific dependencies were not
fully represented by this estimate.

Three selected race-enabled package regression suites
completed in approximately three seconds on initial execution.
The second execution reported three native Go cache hits
and completed within the one-second measurement resolution.
Forced fresh execution again required approximately three seconds.

Native Go test caching remains available for development
tests. The independent race package cache supports the
canonical three-repetition execution contract.

## Module qualification

Run the independent module regressions with:

~~~bash
python3 -B -m unittest discover \
    -s tools/qualification_cache/tests -q
~~~

The canonical infrastructure gate also executes these
regressions.

See [Contributing](../../CONTRIBUTING.md) for the developer
workflow and [CI cache policy](../../.github/CI-CACHE.md)
for the independent hosted Nix cache.

The local qualification cache cannot replace native
Hyper-V acceptance, security analysis or independently
executed qualification regressions.

## Generic gate profiles

Generic cache scopes are declared in the same
[qualification-cache.toml](../../qualification-cache.toml)
profile under the schema-2 `gates` collection.

Each scope declares its gate identifier, required paths,
excluded roots, excluded suffixes and runtime tools.
The executable script and cache permission are acquired
from the authoritative quality gate manifest.

An empty collection disables generic gate caching without
disabling the existing Go test cache.

| Field | Responsibility |
| --- | --- |
| `id` | Stable generic gate identity |
| `required_paths` | Mandatory input paths |
| `excluded_roots` | Roots eligible for conservative exclusions |
| `excluded_suffixes` | Suffixes eligible for conservative exclusions |
| `runtime_tools` | Explicit pinned runtime executable dependencies |
| `packages` | Explicit test package allowlist for the tests gate |

An exclusion requires both the declared root and suffix
to match. Required inputs cannot be excluded.

The default is conservative source inventory inclusion.
Unknown ignored inputs and unsafe file identities prevent
cached reuse.

Runtime eligibility includes pinned Nix tool identities,
effective environment settings, platform identity, and
temporary filesystem identity.

Pinned Python paths must resolve into the Nix store.
External runtime injections prevent cached reuse.

Generic results reside in separate gate namespaces:

~~~text
.git/hvc-qualification-cache/gates/
~~~

Only successful output-free gate executions are eligible.
Changed input identities, interrupted execution, failed
execution, and invalid evidence prevent successful reuse.

Generic canonical cache receipts support at most 512 KiB
of original gate log data. Larger or unusable cached logs
require fresh execution.

Local evidence remains a trusted development mechanism,
not a signed remote attestation.

### Real granular cache evaluation

An isolated pilot executed the actual shell qualification
in the pinned Nix development environment.

| Execution | Duration |
| --- | ---: |
| Cold gate execution | 3.120 seconds |
| Warm gate execution | 1.286 seconds |
| Warm after independent Go source addition | 1.305 seconds |

The measured warm execution was approximately 2.43 times
faster, with a 58.8 percent runtime reduction.

Adding an independent Go source file preserved the
experimental shell fingerprint.

Adding a shell source file invalidated that fingerprint.

This pilot demonstrates actual granular execution,
storage, reuse, and invalidation. It does not by itself
establish complete dependency qualification for permanent
cache activation.

The original project cache policy was restored following
the pilot.

### Development tooling cache

The development-regressions gate qualifies the independent
development tool modules.

Its source scope excludes only Go files beneath cmd and
internal. The gate has been executed successfully in an
isolated worktree without those product source files.

Nix, toolchain, environment, acceptance and security
qualification remain fresh.

### Native race package cache

The tests gate can declare independently qualified packages
in its existing cache profile. Initially these are the
guest, host and gateway packages.

Package identities include the compiled race test binary,
native execution arguments, scoped repository inputs and
the qualified Go and Nix runtime environment.

Only Go files beneath `internal/acceptance/framework`
are excluded from the general package source scope.
Changes to compiled package dependencies still invalidate
their binary identities. Non-Go fixtures remain included.

The native verbose Go test mode is preserved. Successful
package output is converted afterwards using `go tool test2json`.
Direct JSON execution is intentionally avoided because it
changes standard stream handling.

Successful package evidence is independently validated
before storage and reuse. Three complete repetitions are
mandatory. Evidence is bounded to 8 MiB per package.

Package cache entries reside in
`.git/hvc-qualification-cache/gates/race-packages/`.

Losslessly compressed receipts are validated by the
qualification runner independently of cache storage.
Unknown inputs, unavailable identities and invalid evidence
prevent cached reuse.

The development evaluation recorded:

| Race execution | Duration |
| --- | ---: |
| Previous complete fresh execution | 240.31 seconds |
| Warm execution after a framework Go change | 75.23 seconds |
| Observed reduction | 68.7 percent |

The warm execution reused three packages and freshly
executed the remaining 32 packages.

These measurements concern the race execution stage,
not the complete qualification duration. Cached results
remain local development evidence and do not replace
fresh CI qualification.
