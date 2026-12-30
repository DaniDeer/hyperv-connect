"""Filesystem and phase boundaries for declared file deletions."""

import runpy
import unittest
from pathlib import Path

from tools.qualification.repository import (
    RepositoryError,
    verify_baseline,
    verify_scope,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_repository.py"))
)


class DeletionContractBoundaryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES[
            "QualificationRepositoryTests"
        ]("test_baseline_valid")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest
        self.roles = self.fixture.roles

        self.entry = self.manifest["files"][0]
        self.path = self.root / self.entry["path"]

    def verify_scope(self):
        verify_scope(
            self.root,
            self.manifest,
            self.roles,
        )

    def prepare_deletion(self):
        self.entry["operation"] = "delete"
        self.fixture.prepare_red_changes()
        self.path.unlink()

    def test_selected_documentation_deletion(self):
        self.manifest["files"].append({
            "path": "README.md",
            "operation": "delete",
            "role": "documentation",
        })

        self.fixture.prepare_red_changes()

        (self.root / "README.md").unlink()
        self.roles.add("documentation")

        self.verify_scope()

    def test_mixed_file_operations(self):
        self.prepare_deletion()

        self.manifest["files"].append({
            "path": "README.md",
            "operation": "modify",
            "role": "implementation",
        })

        self.fixture.write(
            "README.md",
            "Qualified modification\n",
        )

        self.verify_scope()

    def test_staged_deletion_rejected(self):
        self.prepare_deletion()

        self.fixture.git(
            "add",
            "-u",
            "--",
            self.entry["path"],
        )

        with self.assertRaises(RepositoryError):
            self.verify_scope()

    def test_deletion_replaced_by_directory_rejected(self):
        self.prepare_deletion()
        self.path.mkdir()

        with self.assertRaises(RepositoryError):
            self.verify_scope()

    def test_deletion_replaced_by_dangling_symlink_rejected(self):
        self.prepare_deletion()

        self.path.symlink_to(
            self.root / "missing-target",
        )

        with self.assertRaises(RepositoryError):
            self.verify_scope()

    def test_symlink_baseline_deletion_rejected(self):
        self.path.unlink()
        self.path.symlink_to(self.root / "README.md")

        self.fixture.git("add", "--", self.entry["path"])
        self.fixture.git("commit", "-qm", "Symlink fixture")

        self.manifest["baseline"] = self.fixture.git(
            "rev-parse",
            "HEAD",
        )

        self.entry["operation"] = "delete"

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_direct_manifest_cannot_delete_regression(self):
        self.manifest["files"].append({
            "path": "README.md",
            "operation": "delete",
            "role": "regression",
        })

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)


if __name__ == "__main__":
    unittest.main()
