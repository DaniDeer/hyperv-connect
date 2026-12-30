# Local Qualification Cache

The local qualification cache is an optional development
tool for reusing successful canonical Go test results.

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
| `just verify-all` | All six fresh canonical quality gates |
| `just verify-all-cached` | All gates with optional local test result reuse |
| `just qualification-final EVIDENCE` | Fresh milestone qualification |
| `just qualification-final-cached EVIDENCE` | Milestone qualification with optional test result reuse |

Only the canonical Go test gate supports qualification
result caching. The other five gates always execute.

## Architecture

The cache is an execution wrapper around the canonical
test script. The canonical scripts do not import or invoke
the local qualification cache.

| Component | Responsibility |
| --- | --- |
| `config.py` | Strict declarative profile acquisition |
| `inputs.py` | Source, fixture and configuration identities |
| `runtime.py` | Effective runtime and toolchain identities |
| `storage.py` | Atomic storage and verified result acquisition |
| `execution.py` | Cache lookup, execution and invalidation |
| `gate.py` | Local command interface and evidence publication |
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

Fresh milestone finalization rejects cached test evidence.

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

All fields are required. The research and distribution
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

The `test-dev` recipe enables the native Go package test
cache while retaining race detection.

The canonical test gate explicitly executes race-enabled
regressions with three repetitions and a separate coverage
execution. These explicit repetition parameters disable
native Go test result reuse.

RED, GREEN and Boundary phases execute their selected
regressions independently and do not consume cached
qualification results.

No custom package-level qualification result cache is
implemented. Such a cache would require independent
qualification of transitive inputs, dynamic test dependencies
and aggregate coverage semantics.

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

These results justify using the native Go package cache
for development rather than implementing a second
package-level cache.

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
