"""Integrity boundaries for controlled deletion integration."""

import runpy
import unittest
from pathlib import Path


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_deletion_commit.py"))
)


class DeletionCommitBoundaryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["DeletionCommitTests"](
            "test_commit_implementation_deletion"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

    def prepare(self, **kwargs):
        self.fixture.prepare(**kwargs)

        self.root = self.fixture.root
        self.directory = self.fixture.directory
        self.deleted = self.fixture.deleted

    def test_removed_evidence_and_recreated_file_rejected(self):
        self.prepare(implementation=True)

        self.deleted.unlink()

        name = self.fixture.manifest["files"][0]["path"]

        (self.root / name).write_bytes(
            self.fixture.fixture.originals[name]
        )

        self.fixture.reject()

    def test_deletion_evidence_symlink_rejected(self):
        self.prepare(implementation=True)

        content = self.deleted.read_text()
        self.deleted.unlink()

        target = self.directory / "foreign-identities.txt"
        target.write_text(content)

        self.deleted.symlink_to(target)

        self.fixture.reject()

    def test_duplicate_deletion_record_rejected(self):
        self.prepare(implementation=True)

        content = self.deleted.read_text()

        self.deleted.write_text(content + content)

        self.fixture.reject()

    def test_changed_manifest_digest_rejected(self):
        self.prepare(implementation=True)

        (self.directory / "manifest.sha256").write_text(
            "0" * 64 + "\n"
        )

        self.fixture.reject()

    def test_undeclared_additional_deletion_rejected(self):
        self.prepare(implementation=True)

        (self.root / "README.md").unlink()

        self.fixture.reject()

    def test_deleted_path_replaced_by_directory_rejected(self):
        self.prepare(implementation=True)

        name = self.fixture.manifest["files"][0]["path"]

        (self.root / name).mkdir()

        self.fixture.reject()


if __name__ == "__main__":
    unittest.main()
