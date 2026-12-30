"""Integrity boundaries for final deletion qualification."""

import json
import runpy
import unittest
from pathlib import Path

from tools.qualification.finalize import (
    FinalizationError,
    finalize_qualification,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_deletion_finalize.py"))
)


class DeletionFinalizeBoundaryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["DeletionFinalizeTests"](
            "test_finalize_implementation_deletion"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

    def prepare(self, **kwargs):
        self.fixture.prepare(**kwargs)

        self.root = self.fixture.root
        self.directory = self.fixture.directory
        self.evidence = self.fixture.evidence

        self.present = self.directory / "milestone.sha256"
        self.deleted = (
            self.directory / "milestone.deleted.sha256"
        )

    def reject(self, run=None):
        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.evidence,
                run=(
                    self.fixture.run_command
                    if run is None
                    else run
                ),
            )

        self.assertFalse(self.present.exists())

    def test_existing_dangling_evidence_symlink_rejected(self):
        self.prepare(implementation=True)

        self.deleted.symlink_to(
            self.directory / "missing-target",
        )

        self.reject()

        self.assertEqual(self.fixture.calls, [])
        self.assertTrue(self.deleted.is_symlink())

    def test_failed_canonical_execution_with_deletions(self):
        self.prepare(implementation=True)

        def run(root, command, log_path):
            self.fixture.run_command(
                root,
                command,
                log_path,
            )

            return 1

        self.reject(run)

        self.assertEqual(len(self.fixture.calls), 1)
        self.assertFalse(self.deleted.exists())

    def test_tampered_boundary_identity_rejected(self):
        self.prepare(implementation=True)

        path = self.directory / "boundary.json"

        value = json.loads(path.read_text())
        name = self.fixture.manifest["files"][0]["path"]

        value["identities"][name] = (
            "deleted:" + "0" * 64
        )

        path.write_text(json.dumps(value))

        self.reject()

        self.assertEqual(self.fixture.calls, [])
        self.assertFalse(self.deleted.exists())

    def test_documentation_recreated_during_execution(self):
        self.prepare(documentation=True)

        self.fixture.restore_during_execution = "README.md"

        self.reject()

        self.assertEqual(len(self.fixture.calls), 1)
        self.assertFalse(self.deleted.exists())

    def test_evidence_created_during_execution_rejected(self):
        self.prepare(implementation=True)

        def run(root, command, log_path):
            result = self.fixture.run_command(
                root,
                command,
                log_path,
            )

            self.deleted.write_text("Unexpected evidence\n")

            return result

        self.reject(run)

        self.assertEqual(
            self.deleted.read_text(),
            "Unexpected evidence\n",
        )

        self.assertEqual(len(self.fixture.calls), 1)


if __name__ == "__main__":
    unittest.main()
