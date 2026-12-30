"""Integrity boundaries for persisted deletion identities."""

import json
import runpy
import unittest
from pathlib import Path

from tools.qualification.repository import (
    RepositoryError,
    record_change_identities,
    verify_change_identities,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_deletion_phases.py"))
)


class DeletionPhaseBoundaryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["DeletionPhaseTests"](
            "test_valid_deletion_red"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest
        self.path = self.fixture.path
        self.name = self.fixture.name

        self.phase = self.fixture.fixture

    def record(self):
        return record_change_identities(
            self.root,
            self.manifest,
            [self.name],
        )

    def verify(self, identities):
        verify_change_identities(
            self.root,
            self.manifest,
            identities,
        )

    def test_exact_baseline_identity(self):
        self.fixture.prepare_red()

        expected = {
            self.name: self.fixture.identity,
        }

        self.assertEqual(self.record(), expected)

        self.verify(expected)

    def test_wrong_baseline_digest_rejected(self):
        self.fixture.prepare_red()

        with self.assertRaises(RepositoryError):
            self.verify({
                self.name: "deleted:" + "0" * 64,
            })

    def test_recreated_file_rejected(self):
        self.fixture.prepare_red()

        identities = self.record()

        self.path.write_bytes(self.fixture.original)

        with self.assertRaises(RepositoryError):
            self.verify(identities)

    def test_dangling_symlink_rejected(self):
        self.fixture.prepare_red()

        self.path.symlink_to(
            self.root / "missing-target",
        )

        with self.assertRaises(RepositoryError):
            self.record()

    def test_undeclared_identity_rejected(self):
        self.fixture.prepare_red()

        with self.assertRaises(RepositoryError):
            record_change_identities(
                self.root,
                self.manifest,
                ["README.md"],
            )

    def test_duplicate_identity_rejected(self):
        self.fixture.prepare_red()

        with self.assertRaises(RepositoryError):
            record_change_identities(
                self.root,
                self.manifest,
                [self.name, self.name],
            )

    def test_tampered_red_deletion_rejected_before_green(self):
        self.fixture.prepare_red()
        self.phase.execute("red")

        path = self.fixture.directory / "red.json"

        value = json.loads(path.read_text())
        value["identities"][self.name] = "deleted:" + "0" * 64

        path.write_text(json.dumps(value))

        self.phase.reject("green")

    def test_tampered_green_deletion_rejected_before_boundary(self):
        self.fixture.prepare_red()

        self.phase.execute("red")
        self.phase.execute("green")
        self.phase.prepare_boundary()

        path = self.fixture.directory / "green.json"

        value = json.loads(path.read_text())
        value["identities"][self.name] = "deleted:" + "0" * 64

        path.write_text(json.dumps(value))

        self.phase.reject("boundary")


if __name__ == "__main__":
    unittest.main()
