"""Independent publication contracts for qualified file deletions."""

import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path

from tools.qualification.push import (
    PushError,
    push_qualified,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_deletion_commit.py"))
)


class DeletionPushTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["DeletionCommitTests"](
            "test_commit_implementation_deletion"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.baseline = self.fixture.baseline

        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.remote = Path(temporary.name) / "remote.git"

        subprocess.run(
            [
                "git",
                "init",
                "--bare",
                "--quiet",
                "--initial-branch=main",
                str(self.remote),
            ],
            capture_output=True,
            check=True,
        )

        self.git(
            "remote",
            "add",
            "origin",
            str(self.remote),
        )

        self.git(
            "push",
            "origin",
            f"{self.baseline}:refs/heads/main",
        )

        self.git(
            "config",
            "branch.main.remote",
            "origin",
        )

        self.git(
            "config",
            "branch.main.merge",
            "refs/heads/main",
        )

    def git(self, *arguments):
        return self.fixture.git(*arguments)

    def remote_git(self, *arguments):
        result = subprocess.run(
            [
                "git",
                "--git-dir",
                str(self.remote),
                *arguments,
            ],
            capture_output=True,
            check=True,
            text=True,
        )

        return result.stdout.strip()

    def remote_head(self):
        return self.remote_git(
            "rev-parse",
            "refs/heads/main",
        )

    def prepare(self, **kwargs):
        self.fixture.prepare(**kwargs)

        self.directory = self.fixture.directory
        self.evidence = self.fixture.evidence
        self.deleted = self.fixture.deleted

        self.revision = self.fixture.execute()

        self.assertEqual(
            self.remote_head(),
            self.baseline,
        )

    def execute(self):
        try:
            return push_qualified(
                self.root,
                self.evidence,
            )
        except PushError as error:
            self.fail(f"Valid deletion publication rejected: {error}")

    def reject(self):
        local = self.git("rev-parse", "HEAD")
        remote = self.remote_head()
        status = self.git("status", "--porcelain")

        with self.assertRaises(PushError):
            push_qualified(
                self.root,
                self.evidence,
            )

        self.assertEqual(self.remote_head(), remote)

        self.assertEqual(
            self.git("rev-parse", "HEAD"),
            local,
        )

        self.assertEqual(
            self.git("status", "--porcelain"),
            status,
        )

        self.assertFalse(
            (
                self.directory / "published-revision.txt"
            ).exists()
        )

    def verify_publication(self):
        self.assertEqual(
            self.execute(),
            self.revision,
        )

        self.assertEqual(
            self.remote_head(),
            self.revision,
        )

        self.assertEqual(
            self.remote_git(
                "rev-parse",
                f"{self.revision}^",
            ),
            self.baseline,
        )

        deleted = self.fixture.fixture.deleted

        for name in deleted:
            self.assertEqual(
                self.remote_git(
                    "ls-tree",
                    "-r",
                    "--name-only",
                    self.revision,
                    "--",
                    name,
                ),
                "",
            )

        self.assertEqual(
            (
                self.directory / "published-revision.txt"
            ).read_text().strip(),
            self.revision,
        )

    def test_publish_implementation_deletion(self):
        self.prepare(implementation=True)

        self.verify_publication()

    def test_publish_documentation_deletion(self):
        self.prepare(documentation=True)

        self.verify_publication()

    def test_publish_multiple_deletions(self):
        self.prepare(
            implementation=True,
            documentation=True,
        )

        self.verify_publication()

    def test_repeated_deletion_publication(self):
        self.prepare(implementation=True)

        self.verify_publication()

        receipt = (
            self.directory / "published-revision.txt"
        )

        original = receipt.read_bytes()

        self.assertEqual(self.execute(), self.revision)
        self.assertEqual(receipt.read_bytes(), original)
        self.assertEqual(self.remote_head(), self.revision)

    def test_missing_deletion_evidence_rejected(self):
        self.prepare(implementation=True)

        self.deleted.unlink()

        self.reject()

    def test_changed_deletion_digest_rejected(self):
        self.prepare(implementation=True)

        name = self.fixture.manifest["files"][0]["path"]

        self.deleted.write_text(
            "0" * 64 + f"  {name}\n"
        )

        self.reject()

    def test_deleted_manifest_missing_rejected(self):
        self.prepare(implementation=True)

        (self.directory / "manifest.json").unlink()

        self.reject()

    def test_recreated_ignored_deleted_file_rejected(self):
        self.prepare(implementation=True)

        name = self.fixture.manifest["files"][0]["path"]

        exclude = self.root / ".git/info/exclude"

        with exclude.open("a") as stream:
            stream.write(f"\n/{name}\n")

        path = self.root / name

        path.parent.mkdir(
            parents=True,
            exist_ok=True,
        )

        path.write_bytes(
            self.fixture.fixture.originals[name]
        )

        self.assertEqual(
            self.git("status", "--porcelain"),
            "",
        )

        self.reject()


if __name__ == "__main__":
    unittest.main()
