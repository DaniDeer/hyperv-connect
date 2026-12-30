"""Independent final qualification contracts for file deletions."""

import hashlib
import json
import runpy
import unittest
from pathlib import Path

from tools.qualification.finalize import (
    FinalizationError,
    finalize_qualification,
)
from tools.qualification.phases import start_qualification


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_phases.py"))
)

GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)


class DeletionFinalizeTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["QualificationPhaseTests"](
            "test_valid_complete_sequence"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest

        self.deleted = {}
        self.originals = {}
        self.calls = []
        self.restore_during_execution = None

    def declare_deletion(self, entry):
        entry["operation"] = "delete"

        name = entry["path"]
        original = (self.root / name).read_bytes()

        self.originals[name] = original

        self.deleted[name] = hashlib.sha256(
            original
        ).hexdigest()

    def prepare(
        self,
        *,
        implementation=False,
        documentation=False,
    ):
        if implementation:
            self.declare_deletion(
                self.manifest["files"][0]
            )

        if documentation:
            entry = {
                "path": "README.md",
                "operation": "delete",
                "role": "documentation",
            }

            self.declare_deletion(entry)
            self.manifest["files"].append(entry)

        self.fixture.manifest_path.write_text(
            json.dumps(self.manifest),
            encoding="utf-8",
        )

        self.evidence = start_qualification(
            self.root,
            self.fixture.manifest_path,
        )

        self.directory = self.root / self.evidence

        self.fixture.evidence = self.evidence
        self.fixture.directory = self.directory

        self.fixture.manifest_path = (
            self.directory / "manifest.json"
        )

        self.fixture.manifest_digest = (
            self.directory / "manifest.sha256"
        ).read_text().strip()

        self.fixture.prepare_red()

        if implementation:
            name = self.manifest["files"][0]["path"]
            (self.root / name).unlink()

        self.fixture.execute("red")

        if not implementation:
            self.fixture.prepare_green()

        self.fixture.execute("green")

        self.fixture.prepare_boundary()
        self.fixture.execute("boundary")

        if documentation:
            (self.root / "README.md").unlink()

    def run_command(self, root, command, log_path):
        self.calls.append(list(command))

        transcript = "".join(
            f"PASS: verify-{gate}.sh (1s)\n"
            for gate in GATES
        )

        transcript += (
            "All 6 quality gates passed in 6s.\n"
        )

        log_path.write_text(
            transcript,
            encoding="utf-8",
        )

        if self.restore_during_execution is not None:
            name = self.restore_during_execution

            (self.root / name).write_bytes(
                self.originals[name]
            )

        return 0

    def execute(self):
        try:
            return finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_command,
            )
        except FinalizationError as error:
            self.fail(f"Valid final deletion rejected: {error}")

    def reject(self):
        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_command,
            )

    def verify_final_evidence(self):
        identities = self.execute()

        present = {
            entry["path"]: hashlib.sha256(
                (self.root / entry["path"]).read_bytes()
            ).hexdigest()
            for entry in self.manifest["files"]
            if entry["operation"] != "delete"
        }

        expected = dict(present)

        expected.update({
            name: f"deleted:{digest}"
            for name, digest in self.deleted.items()
        })

        self.assertEqual(identities, expected)

        expected_present = "".join(
            f"{digest}  {name}\n"
            for name, digest in sorted(present.items())
        )

        expected_deleted = "".join(
            f"{digest}  {name}\n"
            for name, digest in sorted(self.deleted.items())
        )

        self.assertEqual(
            (self.directory / "milestone.sha256").read_text(),
            expected_present,
        )

        self.assertEqual(
            (
                self.directory / "milestone.deleted.sha256"
            ).read_text(),
            expected_deleted,
        )

        for name in self.deleted:
            self.assertFalse((self.root / name).exists())

        self.assertEqual(len(self.calls), 1)

    def test_finalize_implementation_deletion(self):
        self.prepare(implementation=True)

        self.verify_final_evidence()

    def test_finalize_documentation_deletion(self):
        self.prepare(documentation=True)

        self.verify_final_evidence()

    def test_finalize_multiple_deletions(self):
        self.prepare(
            implementation=True,
            documentation=True,
        )

        self.verify_final_evidence()

    def test_recreated_file_during_canonical_rejected(self):
        self.prepare(implementation=True)

        self.restore_during_execution = (
            self.manifest["files"][0]["path"]
        )

        self.reject()

        self.assertEqual(len(self.calls), 1)

        self.assertFalse(
            (self.directory / "milestone.sha256").exists()
        )

        self.assertFalse(
            (
                self.directory / "milestone.deleted.sha256"
            ).exists()
        )

    def test_existing_deletion_evidence_rejected(self):
        self.prepare()

        path = self.directory / "milestone.deleted.sha256"

        path.write_text("Protected evidence\n")

        self.reject()

        self.assertEqual(self.calls, [])

        self.assertEqual(
            path.read_text(),
            "Protected evidence\n",
        )

    def test_ordinary_finalization_without_deletion_evidence(self):
        self.prepare()

        identities = self.execute()

        self.assertTrue(identities)

        self.assertFalse(
            (
                self.directory / "milestone.deleted.sha256"
            ).exists()
        )

    def test_missing_documentation_deletion_rejected(self):
        self.prepare(documentation=True)

        (self.root / "README.md").write_bytes(
            self.originals["README.md"]
        )

        self.reject()

        self.assertEqual(self.calls, [])


if __name__ == "__main__":
    unittest.main()
