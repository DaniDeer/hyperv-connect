"""Supplementary baseline-bound qualification integration boundaries."""

import hashlib
import runpy
import unittest
from pathlib import Path

from tools.qualification.commit import CommitError, commit_qualified
from tools.qualification.finalize import (
    FinalizationError,
    finalize_qualification,
)
from tools.qualification.phases import PhaseError, qualify_phase
from tools.qualification.push import PushError, push_qualified
from tools.qualification.test_runner import RunnerError, build_test_command


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_profile_integration.py"))
)

profile = FIXTURES["profile"]

CUSTOM_GATES = FIXTURES["CUSTOM_GATES"]

SUCCESS_LOG = (
    "=== Race-enabled regression ===\n"
    "PASS\n"
    "=== Coverage collection ===\n"
    "=== Coverage summary ===\n"
    "total: 95.0%\n"
    "=== HTML coverage report ===\n"
    "All Go test checks passed.\n"
)


def cached_proof():
    identity = hashlib.sha256(
        SUCCESS_LOG.encode("utf-8")
    ).hexdigest()

    return (
        "=== Cached Go test evidence ===\n"
        + SUCCESS_LOG
        + "\n"
        + f"CACHED: verify-tests.sh (input={'a' * 64} log={identity})\n"
    )


def canonical_log(gates, *, cached=False, total=None):
    records = []

    for gate in gates:
        if gate == "tests" and cached:
            records.append(cached_proof())
        else:
            records.append(f"PASS: verify-{gate}.sh (1s)\n")

    count = len(gates) if total is None else total

    records.append(
        f"All {count} quality gates passed in 3s.\n"
    )

    return "".join(records)


class ProfileIntegrationBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = FIXTURES[
            "QualificationProfileIntegrationTests"
        ]

        self.fixture = fixture_class(
            "test_phase_uses_declared_timeouts"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.commands = []

    def start(self, **kwargs):
        self.fixture.start(profile(**kwargs))

        self.directory = self.fixture.directory
        self.evidence = self.fixture.evidence

    def corrupt_identity(self):
        self.fixture.identity.write_text("0" * 64 + "\n")

    def executor(self, transcript):
        def execute(root, command, log_path):
            self.commands.append(list(command))
            log_path.write_text(transcript)
            return 0

        return execute

    def finalize(self, transcript, *, cached=False):
        return finalize_qualification(
            self.root,
            self.evidence,
            run=self.executor(transcript),
            cached=cached,
        )

    def reject_final(self, transcript, *, cached=False):
        with self.assertRaises(FinalizationError):
            self.finalize(transcript, cached=cached)

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

    def commit(self):
        return commit_qualified(
            self.root,
            self.evidence,
            self.fixture.manifest["commitMessage"],
        )

    def test_phase_identity_changed_during_execution(self):
        self.start()

        self.fixture.fixture.prepare_red_changes()

        def run(command, **kwargs):
            result = self.fixture.run_phase(command, **kwargs)
            self.corrupt_identity()
            return result

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.evidence,
                "red",
                run=run,
            )

        self.assertEqual(len(self.fixture.calls), 1)

        self.assertFalse(
            (self.directory / "red.json").exists()
        )

    def test_final_identity_changed_during_execution(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()

        def run(root, command, log_path):
            self.commands.append(list(command))
            log_path.write_text(canonical_log(CUSTOM_GATES))
            self.corrupt_identity()
            return 0

        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.evidence,
                run=run,
            )

        self.assertEqual(len(self.commands), 1)

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

    def test_commit_rejects_changed_profile_identity(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()
        self.finalize(canonical_log(CUSTOM_GATES))

        self.corrupt_identity()

        before = self.fixture.fixture.git(
            "status", "--porcelain"
        )

        baseline = self.fixture.fixture.baseline

        with self.assertRaises(CommitError):
            self.commit()

        self.assertEqual(
            self.fixture.fixture.git("rev-parse", "HEAD"),
            baseline,
        )

        self.assertEqual(
            self.fixture.fixture.git("status", "--porcelain"),
            before,
        )

    def test_push_rejects_changed_profile_identity(self):
        self.start(gates=CUSTOM_GATES)
        remote = self.fixture.create_remote()

        self.fixture.prepare()
        self.finalize(canonical_log(CUSTOM_GATES))
        self.commit()

        self.corrupt_identity()

        with self.assertRaises(PushError):
            push_qualified(self.root, self.evidence)

        self.assertEqual(
            self.fixture.fixture.git(
                "--git-dir",
                str(remote),
                "rev-parse",
                "refs/heads/main",
            ),
            self.fixture.fixture.baseline,
        )

        self.assertFalse(
            (self.directory / "published-revision.txt").exists()
        )

    def test_fresh_execution_rejects_cached_evidence(self):
        self.start(
            gates=CUSTOM_GATES,
            cached=("just", "cached"),
        )

        self.fixture.prepare()

        self.reject_final(
            canonical_log(CUSTOM_GATES, cached=True),
        )

        self.assertEqual(
            self.commands,
            [["just", "fresh"]],
        )

    def test_disabled_cache_rejects_cached_commit_evidence(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()

        self.finalize(canonical_log(CUSTOM_GATES))

        (self.directory / "canonical.log").write_text(
            canonical_log(CUSTOM_GATES, cached=True)
        )

        with self.assertRaises(CommitError):
            self.commit()

        self.assertEqual(
            self.fixture.fixture.git("rev-parse", "HEAD"),
            self.fixture.fixture.baseline,
        )

    def test_wrong_gate_order(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()

        self.reject_final(
            canonical_log(("tests", "formatting", "security")),
        )

    def test_wrong_gate_count(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()

        self.reject_final(
            canonical_log(CUSTOM_GATES, total=6),
        )

    def test_duplicate_gate(self):
        self.start(gates=CUSTOM_GATES)
        self.fixture.prepare()

        self.reject_final(
            canonical_log(
                ("formatting", "tests", "tests", "security"),
                total=3,
            ),
        )

    def test_cached_custom_profile_through_publication(self):
        gates = ("tests", "formatting")

        self.start(
            directory="example-qualification",
            gates=gates,
            cached=("just", "cached"),
        )

        self.fixture.create_remote()
        self.fixture.prepare()

        self.finalize(
            canonical_log(gates, cached=True),
            cached=True,
        )

        self.assertEqual(
            self.commands,
            [["just", "cached"]],
        )

        revision = self.commit()

        self.assertEqual(
            push_qualified(self.root, self.evidence),
            revision,
        )

        self.assertEqual(
            self.directory.parent,
            self.root / ".git/example-qualification",
        )

    def test_cached_execution_without_replay(self):
        self.start(
            gates=CUSTOM_GATES,
            cached=("just", "cached"),
        )

        self.fixture.prepare()

        identities = self.finalize(
            canonical_log(CUSTOM_GATES),
            cached=True,
        )

        self.assertTrue(identities)

        self.assertEqual(
            self.commands,
            [["just", "cached"]],
        )

    def test_invalid_direct_test_timeout(self):
        suite = self.fixture.manifest["suites"][0]

        for value in (0, -1, 3601, True, "17", None):
            with self.subTest(value=value):
                with self.assertRaises(RunnerError):
                    build_test_command(
                        suite,
                        "red",
                        1,
                        timeout_seconds=value,
                    )


if __name__ == "__main__":
    unittest.main()
