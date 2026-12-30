"""Independent declarative file deletion contracts."""

import json
import runpy
import tempfile
import unittest
from pathlib import Path

from tools.qualification.contract import (
    ContractError,
    load_manifest,
)
from tools.qualification.repository import (
    RepositoryError,
    verify_baseline,
    verify_scope,
)


DIRECTORY = Path(__file__).parent

CONTRACT = runpy.run_path(
    str(DIRECTORY / "test_contract.py")
)

REPOSITORY = runpy.run_path(
    str(DIRECTORY / "test_repository.py")
)


class DeletionManifestTests(unittest.TestCase):

    def load(self, manifest):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "milestone.json"
            path.write_text(json.dumps(manifest))
            return load_manifest(path)

    def verify_valid(self, manifest):
        try:
            self.assertEqual(self.load(manifest), manifest)
        except ContractError as error:
            self.fail(f"Valid deletion rejected: {error}")

    def test_delete_implementation(self):
        manifest = CONTRACT["valid_manifest"]()

        manifest["files"][0]["operation"] = "delete"

        self.verify_valid(manifest)

    def test_delete_documentation(self):
        manifest = CONTRACT["valid_manifest"]()

        manifest["files"].append({
            "path": "docs/obsolete.md",
            "operation": "delete",
            "role": "documentation",
        })

        self.verify_valid(manifest)

    def test_delete_regression_rejected(self):
        manifest = CONTRACT["valid_manifest"]()

        manifest["files"][1]["operation"] = "delete"

        with self.assertRaises(ContractError):
            self.load(manifest)

    def test_delete_boundary_rejected(self):
        manifest = CONTRACT["valid_manifest"]()

        manifest["files"][2]["operation"] = "delete"

        with self.assertRaises(ContractError):
            self.load(manifest)


class DeletionRepositoryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = REPOSITORY[
            "QualificationRepositoryTests"
        ]("test_baseline_valid")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest
        self.roles = self.fixture.roles

        self.entry = self.manifest["files"][0]
        self.path = self.root / self.entry["path"]

    def test_delete_existing_baseline(self):
        self.entry["operation"] = "delete"

        try:
            verify_baseline(self.root, self.manifest)
        except RepositoryError as error:
            self.fail(f"Valid deletion baseline rejected: {error}")

        self.assertTrue(self.path.is_file())

    def test_delete_missing_baseline_rejected(self):
        self.entry["operation"] = "delete"
        self.entry["path"] = "internal/framework/missing.go"

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_delete_selected_file(self):
        self.entry["operation"] = "delete"

        self.fixture.prepare_red_changes()
        self.path.unlink()

        before = self.fixture.git("status", "--porcelain")

        try:
            verify_scope(
                self.root,
                self.manifest,
                self.roles,
            )
        except RepositoryError as error:
            self.fail(f"Declared deletion rejected: {error}")

        self.assertEqual(
            self.fixture.git("status", "--porcelain"),
            before,
        )

    def test_delete_selected_file_still_present(self):
        self.entry["operation"] = "delete"

        self.fixture.prepare_red_changes()

        with self.assertRaises(RepositoryError):
            verify_scope(
                self.root,
                self.manifest,
                self.roles,
            )

    def test_delete_unselected_documentation_preserved(self):
        self.manifest["files"].append({
            "path": "README.md",
            "operation": "delete",
            "role": "documentation",
        })

        self.fixture.prepare_red_changes()

        try:
            verify_scope(
                self.root,
                self.manifest,
                self.roles,
            )
        except RepositoryError as error:
            self.fail(f"Unselected deletion rejected: {error}")

        self.assertTrue(
            (self.root / "README.md").is_file()
        )

    def test_delete_unselected_documentation_rejected(self):
        self.manifest["files"].append({
            "path": "README.md",
            "operation": "delete",
            "role": "documentation",
        })

        self.fixture.prepare_red_changes()
        (self.root / "README.md").unlink()

        with self.assertRaises(RepositoryError):
            verify_scope(
                self.root,
                self.manifest,
                self.roles,
            )

    def test_undeclared_deletion_rejected(self):
        self.fixture.prepare_red_changes()
        (self.root / "README.md").unlink()

        with self.assertRaises(RepositoryError):
            verify_scope(
                self.root,
                self.manifest,
                self.roles,
            )


if __name__ == "__main__":
    unittest.main()
