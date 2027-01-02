# Declarative Quality Gates

The quality gate module provides independently executable
qualification components and declarative orchestration
for local development and hosted CI.

The module is independent of the optional local
qualification result cache.

## Architecture

| Component | Responsibility |
| --- | --- |
| `contract.py` | Strict immutable gate declarations |
| `manifest.py` | Bounded repository manifest acquisition |
| `plan.py` | Complete execution plan preflight |
| `infrastructure/` | Nix, shell, and acceptance infrastructure |
| `development_tooling/` | Development tool and environment qualification |
| `product/` | Go formatting, code, tests, and native verification |
| `repository/` | Repository automation and workflow verification |
| `security/` | Vulnerability verification |
| `documentation/` | Documentation and generated-site verification |
| `tests/` | Independent module and integration regressions |

Each qualification component owns its implementation.

Compatibility scripts under `scripts/` delegate to
the corresponding module-owned verification scripts.

Just recipes and CI workflows compose these components
without duplicating their implementation.

## Configuration

The project execution plan is declared in
[quality-gates.toml](../../quality-gates.toml).

Each gate declaration provides:

| Field | Meaning |
| --- | --- |
| `id` | Unique gate identifier |
| `package` | Logical qualification ownership |
| `script` | Repository-relative executable gate script |
| `cache` | Local cache policy: `never` or `local` |

The declaration order defines canonical execution order.

The manifest is strictly validated before execution.
Missing, unsafe, or invalid gate scripts prevent the
complete execution plan from starting.

Inspect the validated plan using:

~~~bash
python3 -B -m tools.quality_gates.plan .
~~~

## Execution

Run commands within the pinned Nix development environment.

~~~bash
just verify-all
just verify-all-cached
~~~

Both commands consume the same canonical gate declarations.

Hosted CI always executes the fresh canonical path.

The canonical manifest declares thirteen independent
quality gates. Related development tooling scripts share
one package but have independent execution boundaries.

For example:

~~~bash
bash tools/quality_gates/infrastructure/shell/verify.sh
bash tools/quality_gates/infrastructure/nix/verify.sh
bash tools/quality_gates/infrastructure/acceptance/verify-powershell.sh
~~~

Focused execution does not replace complete milestone
qualification.

## Cache integration

The optional [qualification cache](../qualification_cache/README.md)
supports both canonical Go test results and generic
output-free quality gate results.

Independent generic caching requires:

- Explicit local cache authorization.
- A qualified input scope.
- Qualified runtime dependencies.
- Successful execution and complete evidence.
- Stable input and runtime identities.
- Authorization by the committed qualification profile
  when used for milestone finalization.

Cache input scopes and runtime requirements belong to
[qualification-cache.toml](../../qualification-cache.toml).

The quality gate manifest is the sole authority for gate
identifiers, execution order, scripts and cache permissions.
Fresh execution remains independent of cache storage.
The qualification runner binds this manifest to the
committed project baseline.

The development-regressions gate permits local caching.
Go source files under cmd and internal are excluded from
its input identity. All other source inputs remain included.

The remaining infrastructure gates execute fresh.

## Ownership rules

A gate must own its executable qualification behavior.

Do not duplicate checks in Just recipes, workflow definitions,
or compatibility wrappers.

Keep logically related verification scripts together.

Declare shared inputs and transitive dependencies before
enabling cached execution.

Unknown or unqualified dependencies require fresh execution.

Gates with persistent output artifacts require an explicit
artifact identity contract before cached reuse.

## Qualification

Execute the independent module suite using:

~~~bash
python3 -B -m unittest discover \
    -s tools/quality_gates/tests -q
~~~

The canonical infrastructure qualification also executes
these regressions.

See the [qualification runner](../qualification/README.md)
for controlled milestone integration and publication.

### Product test composition

The product test gate owns native race regression execution
and aggregate coverage collection.

Coverage qualification resides in `product/verify-coverage.sh`.
The fresh test gate and optional local cache composition
use this same coverage implementation.

Fresh execution always runs every package. The optional
local cache may reuse explicitly qualified race package
results without duplicating coverage qualification.
