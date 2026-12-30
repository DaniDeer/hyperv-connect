"""Boundary regressions for controlled milestone publication."""

import runpy
import subprocess
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name("test_push.py"))
)

from tools.qualification.push import push_qualified


class QualificationPushBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationPushTests"](
            "test_valid_push"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.evidence = self.fixture.evidence
        self.revision = self.fixture.revision

    def test_repeated_publication_identity(self):
        for _ in range(2):
            self.assertEqual(
                push_qualified(
                    self.root,
                    self.fixture.relative_evidence,
                ),
                self.revision,
            )

        self.assertEqual(
            self.fixture.remote_head(),
            self.revision,
        )

    def test_invalid_publication_receipt(self):
        (self.evidence / "published-revision.txt").write_text(
            self.fixture.baseline + "\n"
        )

        self.fixture.reject()

    def test_symbolic_publication_receipt(self):
        target = self.evidence / "committed-revision.txt"

        (self.evidence / "published-revision.txt").symlink_to(
            target
        )

        self.fixture.reject()

    def test_changed_qualification_identity(self):
        path = self.evidence / "milestone.sha256"

        content = path.read_text()

        path.write_text("0" * 64 + content[64:])

        self.fixture.reject()

    def test_upstream_branch_mismatch(self):
        self.fixture.git(
            "config",
            "branch.main.merge",
            "refs/heads/another-branch",
        )

        self.fixture.reject()

    def test_multiple_publication_destinations(self):
        for _ in range(2):
            self.fixture.git(
                "config",
                "--add",
                "remote.origin.pushurl",
                str(self.fixture.remote),
            )

        self.fixture.reject()

    def test_hidden_worktree_modification(self):
        self.fixture.git(
            "update-index",
            "--assume-unchanged",
            "README.md",
        )

        self.fixture.fixture.write(
            "README.md",
            "Hidden modification\n",
        )

        self.fixture.reject()

    def test_annotated_tags_not_published(self):
        self.fixture.git("config", "push.followTags", "true")
        self.fixture.git("config", "tag.gpgSign", "false")

        self.fixture.git(
            "tag",
            "-a",
            "unpublished-test-tag",
            "-m",
            "Unpublished tag",
        )

        self.assertEqual(
            push_qualified(
                self.root,
                self.fixture.relative_evidence,
            ),
            self.revision,
        )

        tags = subprocess.check_output(
            [
                "git",
                "--git-dir",
                str(self.fixture.remote),
                "tag",
                "--list",
            ],
            text=True,
        )

        self.assertEqual(tags.strip(), "")

    def test_previously_published_branch_rewound(self):
        push_qualified(
            self.root,
            self.fixture.relative_evidence,
        )

        subprocess.run(
            [
                "git",
                "--git-dir",
                str(self.fixture.remote),
                "update-ref",
                "refs/heads/main",
                self.fixture.baseline,
            ],
            capture_output=True,
            check=True,
        )

        self.fixture.reject()


if __name__ == "__main__":
    unittest.main()
