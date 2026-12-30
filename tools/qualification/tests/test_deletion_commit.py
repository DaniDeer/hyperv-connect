"""Controlled integration contracts for qualified file deletions."""

import json
import hashlib
import runpy
import unittest
from pathlib import Path

from tools.qualification.commit import (
    CommitError,
    commit_qualified,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_deletion_finalize.py"))
)


class DeletionCommitTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["DeletionFinalizeTests"](
            "test_finalize_implementation_deletion"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest

        self.repository = self.fixture.fixture.fixture

        self.git("config", "user.name", "Qualification")
        self.git(
            "config",
            "user.email",
            "qualification@example.invalid",
        )
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", "/dev/null")

        self.baseline = self.manifest["baseline"]
        self.message = self.manifest["commitMessage"]

    def git(self, *arguments):
        return self.repository.git(*arguments)

    def prepare(self, **kwargs):
        self.fixture.prepare(**kwargs)
        self.fixture.execute()

        self.directory = self.fixture.directory
        self.evidence = self.fixture.evidence

        self.present = self.directory / "milestone.sha256"
        self.deleted = (
            self.directory / "milestone.deleted.sha256"
        )

    def execute(self):
        try:
            return commit_qualified(
                self.root,
                self.evidence,
                self.message,
            )
        except CommitError as error:
            self.fail(f"Valid qualified deletion rejected: {error}")

    def reject(self):
        before = self.git("status", "--porcelain")

        with self.assertRaises(CommitError):
            commit_qualified(
                self.root,
                self.evidence,
                self.message,
            )

        self.assertEqual(
            self.git("rev-parse", "HEAD"),
            self.baseline,
        )

        self.assertEqual(
            self.git("status", "--porcelain"),
            before,
        )

        self.assertFalse(
            (
                self.directory / "committed-revision.txt"
            ).exists()
        )

    def verify_commit(self):
        revision = self.execute()

        self.assertNotEqual(revision, self.baseline)

        self.assertEqual(
            self.git("rev-parse", "HEAD"),
            revision,
        )

        self.assertEqual(
            self.git("rev-parse", "HEAD^"),
            self.baseline,
        )

        self.assertEqual(
            self.git("status", "--porcelain"),
            "",
        )

        self.assertEqual(
            (
                self.directory / "committed-revision.txt"
            ).read_text().strip(),
            revision,
        )

        operations = {
            "add": "A",
            "modify": "M",
            "delete": "D",
        }

        expected = {
            f"{operations[entry['operation']]}\t{entry['path']}"
            for entry in self.manifest["files"]
        }

        actual = set(self.git(
            "diff-tree",
            "--no-commit-id",
            "--name-status",
            "--no-renames",
            "-r",
            revision,
        ).splitlines())

        self.assertEqual(actual, expected)

        for name in self.fixture.deleted:
            self.assertEqual(
                self.git(
                    "ls-tree",
                    "-r",
                    "--name-only",
                    revision,
                    "--",
                    name,
                ),
                "",
            )

    def test_commit_implementation_deletion(self):
        self.prepare(implementation=True)

        self.verify_commit()

    def test_commit_documentation_deletion(self):
        self.prepare(documentation=True)

        self.verify_commit()

    def test_commit_multiple_deletions(self):
        self.prepare(
            implementation=True,
            documentation=True,
        )

        self.verify_commit()

    def test_missing_deleted_evidence_rejected(self):
        self.prepare(implementation=True)

        self.deleted.unlink()

        self.reject()

    def test_changed_deleted_digest_rejected(self):
        self.prepare(implementation=True)

        name = self.manifest["files"][0]["path"]

        self.deleted.write_text(
            "0" * 64 + f"  {name}\n"
        )

        self.reject()

    def test_recreated_deleted_file_rejected(self):
        self.prepare(implementation=True)

        name = self.manifest["files"][0]["path"]

        (self.root / name).write_bytes(
            self.fixture.originals[name]
        )

        self.reject()

    def test_empty_deletion_evidence_rejected(self):
        self.prepare()

        self.deleted.write_text("")

        self.reject()

    def test_overlapping_identity_evidence_rejected(self):
        self.prepare()

        record = self.present.read_text().splitlines()[0]

        self.deleted.write_text(record + "\n")

        self.reject()

    def test_deletion_without_manifest_rejected(self):
        self.prepare(implementation=True)

        (self.directory / "manifest.json").unlink()

        self.reject()

    def test_manifest_operation_mismatch_rejected(self):
        self.prepare(implementation=True)

        path = self.directory / "manifest.json"

        value = json.loads(path.read_text())
        value["files"][0]["operation"] = "modify"

        payload = json.dumps(value)

        path.write_text(payload)

        digest = hashlib.sha256(
            payload.encode("utf-8")
        ).hexdigest()

        (self.directory / "manifest.sha256").write_text(
            digest + "\n"
        )

        self.reject()

    def test_staged_deletion_rejected(self):
        self.prepare(implementation=True)

        name = self.manifest["files"][0]["path"]

        self.git("add", "-u", "--", name)

        self.reject()


if __name__ == "__main__":
    unittest.main()
