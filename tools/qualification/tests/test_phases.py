"""Independent development qualification phase regressions."""

import hashlib
import json
import runpy
import subprocess
import unittest
from pathlib import Path


DIRECTORY = Path(__file__).resolve().parent

repository_fixtures = runpy.run_path(
    str(DIRECTORY / "test_repository.py")
)

runner_fixtures = runpy.run_path(
    str(DIRECTORY / "test_test_runner.py")
)

from tools.qualification.phases import (
    PhaseError,
    qualify_phase,
    start_qualification,
)


class QualificationPhaseTests(unittest.TestCase):
    def setUp(self):
        self.fixture = repository_fixtures[
            "QualificationRepositoryTests"
        ]("test_baseline_valid")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root

        profile = (
            DIRECTORY.parents[2] / "qualification.toml"
        ).read_bytes()

        (self.root / "qualification.toml").write_bytes(profile)

        manifest = (DIRECTORY.parents[2] / "tools/quality_gates/tests/fixtures/six-gate-manifest.toml").read_bytes()
        (self.root / "quality-gates.toml").write_bytes(manifest)

        self.fixture.git("add", "qualification.toml", "quality-gates.toml")
        self.fixture.git(
            "commit", "-qm", "Declare fixture qualification profile"
        )

        self.fixture.baseline = self.fixture.git("rev-parse", "HEAD")

        self.manifest = self.fixture.manifest
        self.manifest["baseline"] = self.fixture.baseline
        self.manifest["suites"][0]["controls"] = ["TestPlanInvalid"]

        self.directory = (
            self.root / ".git/hvc-qualification/fixture-session"
        )

        self.directory.mkdir(parents=True)

        self.evidence = str(
            self.directory.relative_to(self.root)
        )

        self.manifest_path = self.directory / "manifest.json"

        self.manifest_path.write_text(
            json.dumps(self.manifest),
            encoding="utf-8",
        )

        self.manifest_digest = hashlib.sha256(
            self.manifest_path.read_bytes()
        ).hexdigest()

        (self.directory / "manifest.sha256").write_text(
            self.manifest_digest + "\n"
        )

        (self.directory / "source-revision.txt").write_text(
            self.manifest["baseline"] + "\n"
        )

        (self.directory / "profile.sha256").write_text(
            hashlib.sha256(
                b"qualification-profile-v2\0"
                + hashlib.sha256(profile).digest()
                + hashlib.sha256(manifest).digest()
            ).hexdigest() + "\n"
        )

        self.calls = []
        self.phase = "red"
        self.fail_execution = False

    def identities(self, roles):
        return {
            entry["path"]: hashlib.sha256(
                (self.root / entry["path"]).read_bytes()
            ).hexdigest()
            for entry in self.manifest["files"]
            if entry["role"] in roles
        }

    def receipt(self, phase, roles):
        value = {
            "schemaVersion": 1,
            "phase": phase,
            "baseline": self.manifest["baseline"],
            "manifestSHA256": self.manifest_digest,
            "identities": self.identities(roles),
        }

        (self.directory / f"{phase}.json").write_text(
            json.dumps(value),
            encoding="utf-8",
        )

    def prepare_red(self):
        self.fixture.prepare_red_changes()

    def prepare_green(self):
        self.fixture.write(
            "internal/framework/plan.go",
            "GREEN implementation\n",
        )

    def prepare_boundary(self):
        self.fixture.write(
            "internal/framework/plan_boundary_test.go",
            "Boundary regression\n",
        )

    def run_command(self, command, **_kwargs):
        self.calls.append(list(command))

        if self.fail_execution:
            return subprocess.CompletedProcess(
                command,
                2,
                stdout="",
                stderr="Execution failure",
            )

        results = [
            (
                "TestPlanValid",
                "fail" if self.phase == "red" else "pass",
            ),
            ("TestPlanInvalid", "pass"),
        ]

        if self.phase == "boundary":
            results.append(("TestPlanBoundary", "pass"))

        payload = runner_fixtures["output"](
            results,
            package_result=(
                "fail" if self.phase == "red" else "pass"
            ),
            repetitions=(
                self.manifest["repetitions"]
                if self.phase == "boundary" else 1
            ),
        )

        return subprocess.CompletedProcess(
            command,
            1 if self.phase == "red" else 0,
            stdout=payload,
            stderr="",
        )

    def execute(self, phase):
        self.phase = phase

        try:
            qualify_phase(
                self.root,
                self.evidence,
                phase,
                run=self.run_command,
            )
        except PhaseError as error:
            self.fail(f"Valid qualification phase rejected: {error}")

        self.assertTrue(
            (self.directory / f"{phase}.json").is_file()
        )

    def reject(self, phase, no_execution=True):
        self.phase = phase

        before = len(self.calls)

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.evidence,
                phase,
                run=self.run_command,
            )

        if no_execution:
            self.assertEqual(len(self.calls), before)

    def test_start_valid_session(self):
        try:
            evidence = start_qualification(
                self.root,
                self.manifest_path,
            )
        except PhaseError as error:
            self.fail(f"Valid session rejected: {error}")

        directory = self.root / evidence

        self.assertEqual(
            json.loads(
                (directory / "manifest.json").read_text()
            ),
            self.manifest,
        )

        self.assertTrue(
            (directory / "manifest.sha256").is_file()
        )

        self.assertEqual(
            self.fixture.git("status", "--porcelain"),
            "",
        )

    def test_start_dirty_baseline(self):
        self.prepare_red()

        with self.assertRaises(PhaseError):
            start_qualification(
                self.root,
                self.manifest_path,
            )

    def test_valid_red_phase(self):
        self.prepare_red()
        self.execute("red")

        receipt = json.loads(
            (self.directory / "red.json").read_text()
        )

        self.assertEqual(receipt["phase"], "red")

        self.assertEqual(
            receipt["identities"],
            self.identities({"implementation", "regression"}),
        )

        self.assertEqual(len(self.calls), 1)
        self.assertIn("-count=1", self.calls[0])

    def test_valid_complete_sequence(self):
        self.prepare_red()
        self.execute("red")

        red = (self.directory / "red.json").read_bytes()

        self.prepare_green()
        self.execute("green")

        self.prepare_boundary()
        self.execute("boundary")

        self.assertEqual(
            (self.directory / "red.json").read_bytes(),
            red,
        )

        self.assertEqual(len(self.calls), 3)
        self.assertIn("-count=50", self.calls[-1])

    def test_valid_green_with_boundary_files(self):
        self.prepare_red()

        self.receipt(
            "red",
            {"implementation", "regression"},
        )

        self.prepare_green()
        self.prepare_boundary()

        self.execute("green")
        self.execute("boundary")

    def test_green_without_red(self):
        self.prepare_red()
        self.prepare_green()
        self.reject("green")

    def test_boundary_without_green(self):
        self.prepare_red()
        self.prepare_boundary()
        self.reject("boundary")

    def test_changed_manifest_identity(self):
        self.prepare_red()

        with self.manifest_path.open("a") as stream:
            stream.write("\n")

        self.reject("red")

    def test_changed_red_regression(self):
        self.prepare_red()

        self.receipt(
            "red",
            {"implementation", "regression"},
        )

        self.prepare_green()

        self.fixture.write(
            "internal/framework/plan_test.go",
            "Modified independent regression\n",
        )

        self.reject("green")

    def test_changed_green_implementation(self):
        self.prepare_red()

        self.receipt(
            "red",
            {"implementation", "regression"},
        )

        self.prepare_green()

        self.receipt(
            "green",
            {"implementation", "regression"},
        )

        self.fixture.write(
            "internal/framework/plan.go",
            "Changed after GREEN\n",
        )

        self.prepare_boundary()
        self.reject("boundary")

    def test_unauthorized_file_change(self):
        self.prepare_red()

        self.fixture.write(
            "README.md",
            "Unauthorized modification\n",
        )

        self.reject("red")

    def test_failed_execution_cannot_record_success(self):
        self.prepare_red()
        self.fail_execution = True

        self.reject("red", no_execution=False)

        self.assertFalse(
            (self.directory / "red.json").exists()
        )

    def test_red_evidence_cannot_be_replaced(self):
        self.prepare_red()

        self.receipt(
            "red",
            {"implementation", "regression"},
        )

        before = (self.directory / "red.json").read_bytes()

        self.reject("red")

        self.assertEqual(
            (self.directory / "red.json").read_bytes(),
            before,
        )


if __name__ == "__main__":
    unittest.main()
