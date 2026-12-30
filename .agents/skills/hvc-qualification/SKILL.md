---
name: hvc-qualification
description: Qualify Go milestones with RED, GREEN, Boundary, and Just.
---

# HVC qualification workflow

Use this skill for independently qualified Go implementation
milestones in hyperv-connect. Do not use it as a substitute
for native Windows, Hyper-V, or guest system acceptance.

Follow the repository's AGENTS.md and applicable architectural
decisions. Use existing qualification tools rather than
generating new orchestration scripts.

Follow the module documentation in
`tools/qualification/README.md` for the qualification
lifecycle and evidence contracts.

## 1. Declare the milestone

- Verify that the repository has a clean committed baseline.
- Require its valid committed `qualification.toml`.
- Preserve the bound profile identity for the entire milestone.
- Qualify profile changes under the previous committed policy.
- Choose one coherent development milestone.
- Identify the intended behavior and independent regressions.
- Declare the exact implementation, regression, boundary,
  and documentation files.

- Declare each file operation as `add`, `modify`, or `delete`.
- Use `assets/milestone-refactor.example.json` for milestones
  moving, replacing, or retiring existing files.
- Represent moves as a declared deletion and addition.
- Do not delete the independent regression or Boundary
  files of the current milestone.
- Copy `assets/milestone.example.json` from this skill directory
  to a working manifest under the declared local evidence root.
- The hyperv-connect evidence root is `.git/hvc-qualification/`.
- Replace every example value, including the baseline, package,
  paths, test names, milestone ID, and commit message.
- Use literal Go test names, not regular expressions.
- Select repetitions that are appropriate for the contract.
- Start the session with `just qualification-start MANIFEST`
  before creating or modifying milestone source files.
- Preserve the returned qualification directory as EVIDENCE.

The template is illustrative. It must not be used unchanged.
Do not declare unrelated files or modify the authorized scope
silently after starting a session.

## 2. Establish RED

Create the declared implementation contract and independent
regression tests. A minimal implementation stub is sufficient.

Run `just qualification-red EVIDENCE`.

Require the intended behavioral failures and passing controls.
Compilation failures, skipped tests, crashes, race failures,
and unexpected failures do not establish qualified RED.

Preserve the independent regression identities.

## 3. Establish GREEN

Implement only the declared behavior.

Run `just qualification-green EVIDENCE`.

Do not rewrite independent RED tests merely to obtain GREEN.
If a regression is itself demonstrably incorrect, stop and
establish an explicitly corrected qualification contract.

## 4. Establish Boundary

Add independent boundary tests covering applicable invalid
inputs, limits, cancellation, ownership, failure propagation,
concurrency, and integrity guarantees.

Run `just qualification-boundary EVIDENCE`.

Boundary tests supplement the independent regression contract.
Avoid redundant tests that do not establish new behavior.

If implementation changes are required after GREEN, requalify
GREEN before establishing new Boundary evidence.

## 5. Finalize the milestone

Complete declared documentation changes.

Implementation deletions must already be qualified through
RED, GREEN, and Boundary. Perform declared documentation
deletions during finalization.

When the milestone contains deletions, preserve both
`milestone.sha256` and `milestone.deleted.sha256`.

Run exactly one complete canonical qualification after the
focused phases have succeeded:

- `just qualification-final EVIDENCE` for fresh qualification.
- `just qualification-final-cached EVIDENCE` when permitted
  by the committed profile and explicitly authorized to reuse
  valid local Go test results.

RED, GREEN, and Boundary phases must actually execute.
Security and all other non-test gates remain fresh.
Hosted CI must not use local result caching.

A failed or interrupted finalization does not authorize
integration. Preserve its evidence, explain the failure,
correct the cause, and requalify the affected phases.

## 6. Integrate and publish

After successful final qualification and applicable approval:

- Run `just qualification-commit EVIDENCE MESSAGE`.
- Use the declared milestone commit message.
- Run `just push EVIDENCE` only when publication is authorized.

Do not stage unrelated changes, force-push, bypass the
qualification guards, or alter the recorded evidence.

A missing or inconsistent baseline profile identity blocks
integration and publication. Do not select a working-tree
profile as a replacement for the committed policy.

## Reporting

Report the milestone, behavioral changes, qualification
outcome, evidence directory, and any remaining blockers.

Keep successful execution output concise. Show relevant
diagnostics on failure. Use diagrams for substantial
architectural changes.

Do not generate repetitive shell scripts for functionality
already provided by the canonical Just recipes.
