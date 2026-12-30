"""Independent controlled milestone publication regressions."""

import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

fixtures = runpy.run_path(
    str(Path(__file__).with_name("test_commit.py"))
)

from tools.qualification.commit import commit_qualified
from tools.qualification.push import PushError, push_qualified


class QualificationPushTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationCommitTests"](
            "test_valid_commit"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.evidence = self.fixture.evidence
        self.relative_evidence = self.fixture.relative_evidence
        self.baseline = self.fixture.baseline

        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)

        self.remote = Path(directory.name) / "remote.git"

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

        self.git("remote", "add", "origin", str(self.remote))

        self.git(
            "push",
            "origin",
            f"{self.baseline}:refs/heads/main",
        )

        self.git("config", "branch.main.remote", "origin")
        self.git("config", "branch.main.merge", "refs/heads/main")

        self.revision = commit_qualified(
            self.root,
            self.relative_evidence,
            self.fixture.message,
        )

    def git(self, *arguments):
        return self.fixture.git(*arguments)

    def remote_head(self):
        result = subprocess.run(
            [
                "git",
                "--git-dir",
                str(self.remote),
                "rev-parse",
                "--verify",
                "refs/heads/main",
            ],
            capture_output=True,
            text=True,
            check=False,
        )

        if result.returncode != 0:
            return None

        return result.stdout.strip()

    def reject(self):
        before = self.remote_head()
        local = self.git("rev-parse", "HEAD")
        status = self.git("status", "--porcelain")

        with self.assertRaises(PushError):
            push_qualified(self.root, self.relative_evidence)

        self.assertEqual(self.remote_head(), before)
        self.assertEqual(self.git("rev-parse", "HEAD"), local)
        self.assertEqual(self.git("status", "--porcelain"), status)

    def execute(self):
        try:
            return push_qualified(
                self.root,
                self.relative_evidence,
            )
        except PushError as error:
            self.fail(f"Valid qualified publication rejected: {error}")

    def test_valid_push(self):
        self.assertEqual(self.remote_head(), self.baseline)

        self.assertEqual(self.execute(), self.revision)

        self.assertEqual(self.remote_head(), self.revision)
        self.assertEqual(self.git("status", "--porcelain"), "")

        self.assertEqual(
            (self.evidence / "published-revision.txt").read_text().strip(),
            self.revision,
        )

    def test_already_published(self):
        self.git(
            "push",
            "origin",
            f"{self.revision}:refs/heads/main",
        )

        self.assertEqual(self.execute(), self.revision)
        self.assertEqual(self.remote_head(), self.revision)

    def test_dirty_worktree(self):
        self.fixture.write("README.md", "Unqualified modification\n")
        self.reject()

    def test_wrong_commit_receipt(self):
        (self.evidence / "committed-revision.txt").write_text(
            self.baseline + "\n"
        )

        self.reject()

    def test_missing_commit_receipt(self):
        (self.evidence / "committed-revision.txt").unlink()
        self.reject()

    def test_missing_upstream(self):
        self.git("config", "--unset", "branch.main.merge")
        self.reject()

    def test_missing_remote_branch(self):
        subprocess.run(
            [
                "git",
                "--git-dir",
                str(self.remote),
                "update-ref",
                "-d",
                "refs/heads/main",
            ],
            capture_output=True,
            check=True,
        )

        self.reject()

    def test_divergent_remote_branch(self):
        tree = self.git(
            "rev-parse",
            f"{self.baseline}^{{tree}}",
        )

        foreign = self.git(
            "commit-tree",
            tree,
            "-p",
            self.baseline,
            "-m",
            "Independent remote commit",
        )

        self.git(
            "push",
            "origin",
            f"{foreign}:refs/heads/main",
        )

        self.reject()

    def test_additional_unqualified_commit(self):
        self.fixture.write("unexpected.go", "Unqualified commit\n")

        self.git("add", "unexpected.go")
        self.git("commit", "--quiet", "-m", "Unqualified changes")

        self.reject()

    def test_missing_canonical_qualification(self):
        (self.evidence / "canonical.log").unlink()
        self.reject()

    def test_just_push_recipe(self):
        result = subprocess.run(
            [
                "just",
                "--dry-run",
                "push",
                self.relative_evidence,
            ],
            cwd=ROOT,
            capture_output=True,
            text=True,
            check=False,
        )

        self.assertEqual(result.returncode, 0)

        self.assertIn(
            "tools.qualification.push",
            result.stdout + result.stderr,
        )


if __name__ == "__main__":
    unittest.main()
