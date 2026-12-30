"""Boundary and integration regressions for final qualification."""

import runpy
import sys
import tempfile
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name(
        "test_finalize.py"
    ))
)

from tools.qualification.commit import commit_qualified
from tools.qualification.finalize import (
    FinalizationError,
    _run_canonical,
    finalize_qualification,
)


class QualificationFinalizeBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationFinalizeTests"](
            "test_valid_final_qualification"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.directory = self.fixture.directory

    def test_complete_commit_compatibility(self):
        self.fixture.prepare()
        identities = self.fixture.execute()

        repository = self.fixture.fixture.fixture

        repository.git("config", "user.name", "Qualification")
        repository.git(
            "config",
            "user.email",
            "qualification@example.invalid",
        )
        repository.git("config", "commit.gpgsign", "false")
        repository.git("config", "core.hooksPath", "/dev/null")

        revision = commit_qualified(
            self.root,
            self.fixture.evidence,
            self.fixture.fixture.manifest["commitMessage"],
        )

        self.assertEqual(
            repository.git("rev-parse", "HEAD"),
            revision,
        )

        self.assertEqual(
            repository.git("status", "--porcelain"),
            "",
        )

        changed = repository.git(
            "diff-tree",
            "--no-commit-id",
            "--name-only",
            "-r",
            "HEAD",
        ).splitlines()

        self.assertEqual(set(changed), set(identities))

    def test_source_change_during_final_qualification(self):
        self.fixture.prepare()

        def run(root, command, log_path):
            result = self.fixture.run_command(
                root,
                command,
                log_path,
            )

            (
                root / "internal/framework/plan.go"
            ).write_text("Changed during qualification\n")

            return result

        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.fixture.evidence,
                run=run,
            )

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

    def test_failed_attempt_preserved_and_retry(self):
        self.fixture.prepare()

        self.fixture.returncode = 1

        self.fixture.reject(no_execution=False)

        self.fixture.returncode = 0

        self.fixture.execute()

        self.assertEqual(
            len(list(self.directory.glob(
                "final-attempt.*/canonical.log"
            ))),
            2,
        )

        self.assertTrue(
            (self.directory / "milestone.sha256").is_file()
        )

    def test_missing_independent_red_receipt(self):
        self.fixture.prepare()

        (self.directory / "red.json").unlink()

        self.fixture.reject()

    def test_duplicate_completion_evidence(self):
        self.fixture.prepare()

        self.fixture.transcript += (
            "All 6 quality gates passed in 10s.\n"
        )

        self.fixture.reject(no_execution=False)

    def test_existing_canonical_evidence_is_preserved(self):
        self.fixture.prepare()

        path = self.directory / "canonical.log"

        path.write_text("Existing qualification log\n")

        self.fixture.reject()

        self.assertEqual(
            path.read_text(),
            "Existing qualification log\n",
        )

    def test_actual_streamed_process_execution(self):
        import contextlib
        import io

        with contextlib.redirect_stdout(io.StringIO()) as console:
            with tempfile.TemporaryDirectory() as directory:
                log = Path(directory) / "process.log"

                result = _run_canonical(
                    self.root,
                    [
                        sys.executable,
                        "-c",
                        "print('PASS: verify-tests.sh (1s)')",
                    ],
                    log,
                )

                self.assertEqual(result, 0)

                self.assertEqual(
                    log.read_text(),
                    "PASS: verify-tests.sh (1s)\n",
                )

        self.assertIn("PASS: verify-tests.sh (1s)", console.getvalue())


if __name__ == "__main__":
    unittest.main()
