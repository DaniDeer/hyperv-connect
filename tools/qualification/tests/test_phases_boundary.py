"""Boundary regressions for persistent qualification phases."""

import os
import runpy
import subprocess
import unittest
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[3]

fixtures = runpy.run_path(
    str(Path(__file__).with_name(
        "test_phases.py"
    ))
)

from tools.qualification.phases import PhaseError, qualify_phase


class QualificationPhaseBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationPhaseTests"](
            "test_valid_red_phase"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.directory = self.fixture.directory

    def complete_sequence(self):
        self.fixture.prepare_red()
        self.fixture.execute("red")

        self.fixture.prepare_green()
        self.fixture.execute("green")

        self.fixture.prepare_boundary()
        self.fixture.execute("boundary")

    def test_green_requalification_invalidates_boundary(self):
        self.complete_sequence()

        original_red = (self.directory / "red.json").read_bytes()

        self.fixture.fixture.write(
            "internal/framework/plan.go",
            "Corrected GREEN implementation\n",
        )

        self.fixture.execute("green")

        self.assertFalse(
            (self.directory / "boundary.json").exists()
        )

        self.assertTrue(list(
            self.directory.glob(
                "green-attempt.*/previous-boundary.json"
            )
        ))

        self.assertEqual(
            (self.directory / "red.json").read_bytes(),
            original_red,
        )

        self.fixture.execute("boundary")

    def test_failed_green_requalification_invalidates_old_result(self):
        self.complete_sequence()

        self.fixture.fixture.write(
            "internal/framework/plan.go",
            "Implementation requiring requalification\n",
        )

        self.fixture.fail_execution = True

        self.fixture.reject("green", no_execution=False)

        self.assertFalse(
            (self.directory / "green.json").exists()
        )

        self.assertFalse(
            (self.directory / "boundary.json").exists()
        )

        self.assertTrue(
            (self.directory / "red.json").exists()
        )

    def test_failed_execution_preserves_logs(self):
        self.fixture.prepare_red()
        self.fixture.fail_execution = True

        self.fixture.reject("red", no_execution=False)

        logs = list(
            self.directory.glob(
                "red-attempt.*/suite-1.stderr.log"
            )
        )

        self.assertEqual(len(logs), 1)
        self.assertEqual(logs[0].read_text(), "Execution failure")

    def test_source_change_during_execution(self):
        self.fixture.prepare_red()

        def run(command, **kwargs):
            result = self.fixture.run_command(
                command,
                **kwargs,
            )

            self.fixture.fixture.write(
                "internal/framework/plan_test.go",
                "Changed during qualification\n",
            )

            return result

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.fixture.evidence,
                "red",
                run=run,
            )

        self.assertFalse(
            (self.directory / "red.json").exists()
        )

    def test_symbolic_session_manifest(self):
        self.fixture.prepare_red()

        path = self.directory / "manifest.json"
        target = self.directory / "redirected.json"

        path.rename(target)
        path.symlink_to(target)

        self.fixture.reject("red")

    def test_predecessor_receipt_identity_scope(self):
        self.fixture.prepare_red()

        self.fixture.receipt(
            "red",
            {"implementation"},
        )

        self.fixture.prepare_green()

        self.fixture.reject("green")

    def test_go_environment_isolation(self):
        self.fixture.prepare_red()

        def run(command, **kwargs):
            environment = kwargs["env"]

            self.assertEqual(environment["GOFLAGS"], "")
            self.assertEqual(environment["GOENV"], "off")
            self.assertEqual(environment["GOWORK"], "off")
            self.assertEqual(environment["GOTOOLCHAIN"], "local")
            self.assertNotIn("GOOS", environment)
            self.assertNotIn("GOARCH", environment)

            return self.fixture.run_command(
                command,
                **kwargs,
            )

        with patch.dict(
            os.environ,
            {
                "GOFLAGS": "-run=Unexpected",
                "GOOS": "windows",
                "GOARCH": "arm64",
                "GOWORK": "/unexpected/workspace",
            },
        ):
            qualify_phase(
                self.root,
                self.fixture.evidence,
                "red",
                run=run,
            )

    def test_timeout_preserves_partial_evidence(self):
        self.fixture.prepare_red()

        def run(command, **_kwargs):
            raise subprocess.TimeoutExpired(
                command,
                210,
                output=b"Partial output\n",
                stderr=b"Timeout\n",
            )

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.fixture.evidence,
                "red",
                run=run,
            )

        self.assertFalse(
            (self.directory / "red.json").exists()
        )

        logs = list(
            self.directory.glob(
                "red-attempt.*/suite-1.stdout.jsonl"
            )
        )

        self.assertEqual(len(logs), 1)
        self.assertEqual(logs[0].read_bytes(), b"Partial output\n")

    def test_just_phase_recipes(self):
        for phase in ("start", "red", "green", "boundary"):
            with self.subTest(phase=phase):
                result = subprocess.run(
                    [
                        "just",
                        "--dry-run",
                        f"qualification-{phase}",
                        "example",
                    ],
                    cwd=ROOT,
                    capture_output=True,
                    text=True,
                    check=False,
                )

                self.assertEqual(result.returncode, 0)

                self.assertIn(
                    f"tools.qualification.phases {phase}",
                    result.stdout + result.stderr,
                )


if __name__ == "__main__":
    unittest.main()
