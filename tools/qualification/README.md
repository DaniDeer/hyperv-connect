# Declarative Qualification Runner

The qualification runner provides controlled development
milestones using independently established RED, GREEN,
Boundary, and final qualification phases.

It owns the development qualification lifecycle, evidence
identities, repository scope, controlled commits, and
explicit publication.

It does not replace native system acceptance.

## Architecture

| Component | Responsibility |
| --- | --- |
| `config.py` | Strict immutable project profile acquisition |
| `profile_binding.py` | Committed baseline profile and evidence identities |
| `contract.py` | Strict milestone manifest validation |
| `repository.py` | Repository scope and file operation identities |
| `test_runner.py` | Structured Go test execution and result validation |
| `phases.py` | RED, GREEN, and Boundary orchestration |
| `finalize.py` | Canonical milestone qualification |
| `commit.py` | Controlled integration of qualified changes |
| `push.py` | Explicit qualified commit publication |
| `tests/` | Independent module and integration regressions |

Shared technical primitives reside in
[development_support](../development_support/README.md).

The runner does not depend on the internal implementation
or storage of the optional
[qualification cache](../qualification_cache/README.md).

Just recipes provide a thin project-facing command interface.

## Requirements

Run the qualification commands from the repository root
within the pinned Nix development environment.

The current implementation uses:

- Python standard library.
- Git.
- Go with structured test output and race detection.
- The project's canonical quality gate commands.
- Just as the development command interface.

No additional Python packages are required.

The runner currently targets Git-based Go development
milestones. Project-specific execution policy is declared
outside the implementation.

## Project configuration

Each development tool owns one project configuration.

| Configuration | Responsibility |
| --- | --- |
| [qualification.toml](../../qualification.toml) | Milestone lifecycle, timeouts and canonical commands |
| [quality-gates.toml](../../quality-gates.toml) | Ordered gates, scripts, packages and cache permissions |
| [qualification-cache.toml](../../qualification-cache.toml) | Cache inputs, runtime requirements and storage |

The qualification profile uses schema version 2.

| Field | Responsibility |
| --- | --- |
| `schema_version` | Profile format version |
| `evidence_directory` | Evidence directory within Git metadata |
| `go_test_timeout_seconds` | Go test timeout |
| `go_process_timeout_seconds` | Maximum subprocess duration |
| `fresh_command` | Fresh canonical command arguments |
| `cached_command` | Optional cached canonical command arguments |

Gate selection, order and cache permissions are acquired
from the authoritative quality gate manifest. They must
not be duplicated in the qualification profile.

Unknown fields, duplicate fields, invalid arguments,
unsafe evidence directories and inconsistent timeouts
are rejected.

Commands are argument vectors, not shell expressions.
An empty cached command disables cached qualification.
A configured cached command must differ from the fresh
command and requires an authorized cacheable gate.

### Baseline-bound policy

Both the qualification profile and the quality gate
manifest are acquired from the committed Git baseline.

Their exact byte identities are combined into the
schema-2 profile identity recorded in `profile.sha256`.

Working-tree changes cannot replace baseline policy.
Configuration changes become effective for subsequent
milestones after integration.

When migrating the gate manifest itself, the fresh canonical
dispatcher can explicitly execute the committed gate plan:

~~~bash
bash scripts/verify-all.sh --baseline "$(git rev-parse HEAD)"
~~~

This mode does not modify the working-tree manifest and
does not authorize cached execution.

Previously committed schema-1 profiles retain their
original profile identity and gate authorization contract.

Publication validates the qualified commit against
its parent profile.

### Reuse in other projects

The qualification runner uses shared development support
and the declarative quality gate manifest contract.

It does not depend on gate execution internals or cache
storage. The cache implementation is optional.

A consuming project provides its own configuration,
canonical commands and milestone declarations.

The structured test runner is currently Go-specific.

## Milestone declaration

A versioned JSON manifest declares the intended development
scope before source modifications begin.

Use the repository's
[qualification skill](../../.agents/skills/hvc-qualification/SKILL.md)
and its example manifests.

| Field | Purpose |
| --- | --- |
| `schemaVersion` | Supported manifest schema |
| `id` | Stable milestone identifier |
| `baseline` | Full baseline Git revision |
| `commitMessage` | Intended milestone commit message |
| `repetitions` | Boundary test repetition count |
| `files` | Exact authorized file operations |
| `suites` | Package and test name selections |

The current manifest schema version is 1.

Test selections use literal Go test names, not regular
expressions or unrestricted commands.

## File operations

| Operation | Baseline state | Qualified state |
| --- | --- | --- |
| `add` | File absent | Regular file present |
| `modify` | Regular file present | Modified regular file present |
| `delete` | Regular file present | File absent |

Moves and renames are represented by a deletion and an
addition. Git may subsequently identify them as renames.

The manifest supports the following file roles:

| Role | Qualification responsibility |
| --- | --- |
| `implementation` | Declared implementation changes |
| `regression` | Independent RED regression contract |
| `boundary` | Supplementary boundary regressions |
| `documentation` | Final documentation changes |

Deletion operations are supported for implementation and
documentation roles.

The independent regression and boundary files of the
current milestone cannot be declared for deletion.

Retiring obsolete test files is an implementation change,
not a deletion of the current milestone's test evidence.

A file declared for deletion must exist in the baseline.
Implementation deletions belong to RED and remain
qualified through later phases. Documentation deletions
are performed during finalization.

Undeclared deletions, premature deletions, restored files,
staged changes outside the controlled integration step,
and unsafe file types are rejected.

## Development workflow

Start with a clean committed source baseline containing
a valid project qualification profile.

Copy an example manifest into the local qualification
evidence directory and replace all example values.

For a conventional development milestone use
[the standard template](../../.agents/skills/hvc-qualification/assets/milestone.example.json).

For a migration that removes an obsolete implementation use
[the refactoring template](../../.agents/skills/hvc-qualification/assets/milestone-refactor.example.json).

Start the session before modifying source files:

~~~bash
just qualification-start MANIFEST
~~~

Preserve the returned qualification directory as EVIDENCE.

### RED

Create the declared implementation contract and independent
regression tests.

~~~bash
just qualification-red EVIDENCE
~~~

Require the declared behavioral failures and passing controls.

Compilation errors, crashes, skipped tests, race failures,
and unexpected test results are not qualified RED.

### GREEN

Implement the declared behavior without rewriting the
independent regression contract.

~~~bash
just qualification-green EVIDENCE
~~~

Require all selected regressions and controls to pass.

### Boundary

Establish supplementary regressions for applicable limits,
failure paths, integrity guarantees, ownership, cancellation,
and concurrency.

~~~bash
just qualification-boundary EVIDENCE
~~~

The declared repetition count applies to this phase.

Implementation changes after GREEN require requalification
of GREEN before Boundary evidence can be established again.

### Final qualification

Complete the declared documentation changes.

Execute the complete canonical qualification once after
the focused development phases succeed.

~~~bash
just qualification-final EVIDENCE
~~~

Local development may explicitly enable optional test
result reuse:

~~~bash
just qualification-final-cached EVIDENCE
~~~

Cached finalization must be enabled by the bound project
profile and explicitly selected for the current execution.

The committed quality gate manifest authorizes local
development regression and Go test result caching.

Go test evidence may include independently validated
compressed race package receipts. These are permitted
only within an authorized local race execution stage.

Schema version 2 additionally supports explicitly authorized
generic cached gate evidence.

Fresh finalization rejects all cached qualification evidence.

Failed canonical processes automatically display bounded
diagnostic output from the most recent running gate.
The complete canonical attempt log remains available
for detailed inspection.

RED, GREEN, and Boundary tests always execute independently.

### Commit and publication

After successful final qualification and applicable approval,
integrate the explicitly qualified milestone:

~~~bash
just qualification-commit EVIDENCE MESSAGE
~~~

Publication remains a separate authorized operation:

~~~bash
just push EVIDENCE
~~~

The commit command supports qualified additions,
modifications, and deletions through the same interface.

The push command verifies the local qualified commit,
its parent identity, its repository state, and the remote
publication baseline.

The publication command does not force-push.

## Evidence contract

Qualification evidence resides within the directory
configured by the committed project profile.

For hyperv-connect the configured location is:

~~~text
.git/hvc-qualification/
~~~

| Artifact | Responsibility |
| --- | --- |
| `manifest.json` | Declared milestone |
| `manifest.sha256` | Bound manifest identity |
| `source-revision.txt` | Baseline commit identity |
| `profile.sha256` | Exact committed project profile identity |
| `red.json` | Independent RED evidence |
| `green.json` | Qualified implementation |
| `boundary.json` | Qualified supplementary regressions |
| `canonical.log` | Complete canonical qualification evidence |
| `milestone.sha256` | Qualified present-file identities |
| `milestone.deleted.sha256` | Qualified deleted-file baseline identities |
| `committed-revision.txt` | Verified committed revision |
| `published-revision.txt` | Verified published revision |

Individual execution attempts also retain commands,
structured outputs, diagnostics, and exit status evidence.

The phase receipts use SHA-256 identities for present files.

A deletion identity is represented as `deleted:` followed
by the SHA-256 digest of the original file contents from
the bound baseline Git commit.

The final evidence separates present and deleted files.
Both final identity files use the standard SHA-256 record
format. The deletion identity file is created only when
the milestone contains deletion operations.

The final `milestone.sha256` record remains the completion
marker of successful finalization.

The commit and publication handlers validate the combined
identity scope and its manifest association. Deleted file
identities must match the original baseline contents, while
the qualified resulting state must not contain those files.

An old SHA-256 identity record alone does not establish a
deletion.

## Trust boundaries

The runner verifies:

- Clean and explicitly declared source baselines.
- Committed project policy and exact profile identities.
- Ordered canonical gate evidence and explicit cache authorization.
- Exact phase-specific repository scope.
- Independent predecessor regression identities.
- Actual SHA-256 identities of qualified file contents.
- Original baseline identities and absence of deleted files.
- Structured test outcomes and canonical evidence.
- Exact staged and committed Git change operations.
- Commit parent and committed content identities.
- Local and remote publication state.

A failed, interrupted, or incomplete phase does not
authorize successful integration.

Do not alter recorded evidence to obtain qualification.
Preserve failed execution attempts and requalify affected
phases after correcting the cause.

Evidence is designed for a trusted, cooperatively operated
local development workspace. It is not a cryptographically
signed attestation or protection against a malicious
administrator controlling the complete repository and
evidence directory.

Do not commit or publish local qualification evidence.

## Module qualification

Execute the complete independent module suite:

~~~bash
python3 -B -m unittest discover \
    -s tools/qualification/tests -q
~~~

Focused deletion regressions:

~~~bash
python3 -B -m unittest discover \
    -s tools/qualification/tests \
    -p 'test_deletion*.py' -q
~~~

Focused project profile and lifecycle regressions:

~~~bash
python3 -B -m unittest discover \
    -s tools/qualification/tests \
    -p 'test_profile*.py' -q

python3 -B -m unittest discover \
    -s tools/qualification/tests \
    -p 'test_config*.py' -q
~~~

The canonical infrastructure gate executes the module suite.

The module is importable without the qualification cache.
The publication regressions use temporary local bare Git
repositories and do not publish to external services.

See [Contributing](../../CONTRIBUTING.md) for the complete
project development workflow.
