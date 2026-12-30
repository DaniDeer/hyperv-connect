"""Independent final development qualification regressions."""

import hashlib
import json
import runpy
import subprocess
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

fixtures = runpy.run_path(
    str(Path(__file__).with_name(
        "test_phases.py"
    ))
)

from tools.qualification.finalize import (
    FinalizationError,
    finalize_qualification,
)


GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)


class QualificationFinalizeTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationPhaseTests"](
            "test_valid_complete_sequence"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.directory = self.fixture.directory
        self.evidence = self.fixture.evidence

        self.calls = []
        self.returncode = 0

        self.transcript = "".join(
            f"PASS: verify-{gate}.sh (1s)\n"
            for gate in GATES
        )

        self.transcript += (
            "All 6 quality gates passed in 6s.\n"
        )

    def prepare(self):
        self.fixture.prepare_red()
        self.fixture.execute("red")

        self.fixture.prepare_green()
        self.fixture.execute("green")

        self.fixture.prepare_boundary()
        self.fixture.execute("boundary")

    def run_command(self, root, command, log_path):
        self.calls.append(list(command))

        log_path.write_text(
            self.transcript,
            encoding="utf-8",
        )

        return self.returncode

    def execute(self):
        try:
            return finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_command,
            )
        except FinalizationError as error:
            self.fail(f"Valid final qualification rejected: {error}")

    def reject(self, no_execution=True):
        before = len(self.calls)

        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_command,
            )

        if no_execution:
            self.assertEqual(len(self.calls), before)

    def test_valid_final_qualification(self):
        self.prepare()

        expected = self.fixture.identities({
            "implementation",
            "regression",
            "boundary",
        })

        self.assertEqual(self.execute(), expected)

        self.assertEqual(
            self.calls,
            [[
                "nix",
                "develop",
                "--no-update-lock-file",
                ".#docs",
                "--command",
                "just",
                "verify-all",
            ]],
        )

        recorded = (
            self.directory / "milestone.sha256"
        ).read_text()

        for path, digest in expected.items():
            self.assertIn(f"{digest}  {path}\n", recorded)

        self.assertEqual(
            (self.directory / "canonical.log").read_text(),
            self.transcript,
        )

    def test_final_documentation_changes(self):
        self.fixture.manifest["files"].append({
            "path": "README.md",
            "operation": "modify",
            "role": "documentation",
        })

        payload = json.dumps(self.fixture.manifest)

        self.fixture.manifest_path.write_text(
            payload,
            encoding="utf-8",
        )

        digest = hashlib.sha256(
            payload.encode("utf-8")
        ).hexdigest()

        self.fixture.manifest_digest = digest

        (self.directory / "manifest.sha256").write_text(
            digest + "\n"
        )

        self.prepare()

        self.fixture.fixture.write(
            "README.md",
            "Qualified milestone documentation\n",
        )

        identities = self.execute()

        self.assertIn("README.md", identities)

    def test_missing_boundary_evidence(self):
        self.fixture.prepare_red()
        self.reject()

    def test_changed_qualified_implementation(self):
        self.prepare()

        self.fixture.fixture.write(
            "internal/framework/plan.go",
            "Changed qualified implementation\n",
        )

        self.reject()

    def test_changed_boundary_regression(self):
        self.prepare()

        self.fixture.fixture.write(
            "internal/framework/plan_boundary_test.go",
            "Changed boundary regression\n",
        )

        self.reject()

    def test_unauthorized_documentation(self):
        self.prepare()

        self.fixture.fixture.write(
            "README.md",
            "Unauthorized documentation change\n",
        )

        self.reject()

    def test_failed_canonical_execution(self):
        self.prepare()
        self.returncode = 1

        self.reject(no_execution=False)

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

    def test_incomplete_canonical_results(self):
        self.prepare()

        self.transcript = (
            "PASS: verify-infrastructure.sh (1s)\n"
        )

        self.reject(no_execution=False)

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

    def test_existing_final_evidence(self):
        self.prepare()

        path = self.directory / "milestone.sha256"
        path.write_text("Protected existing evidence\n")

        self.reject()

        self.assertEqual(
            path.read_text(),
            "Protected existing evidence\n",
        )

    def test_just_final_recipe(self):
        result = subprocess.run(
            [
                "just",
                "--dry-run",
                "qualification-final",
                self.evidence,
            ],
            cwd=ROOT,
            capture_output=True,
            text=True,
            check=False,
        )

        self.assertEqual(result.returncode, 0)

        self.assertIn(
            "tools.qualification.finalize",
            result.stdout + result.stderr,
        )


if __name__ == "__main__":
    unittest.main()
