"""Baseline profile acquisition and evidence integrity boundaries."""

import runpy
import unittest
from pathlib import Path

from tools.qualification.config import (
    MAX_PROFILE_BYTES,
    QualificationProfileError,
)

from tools.qualification.profile_binding import (
    load_baseline_profile,
    record_profile_identity,
    verify_profile_identity,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_profile_binding.py"))
)


class ProfileBindingBoundaryTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES[
            "QualificationProfileBindingTests"
        ]("test_committed_baseline_profile")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.path = self.fixture.path
        self.directory = self.fixture.directory
        self.receipt = self.fixture.receipt
        self.baseline = self.fixture.baseline

    def git(self, *arguments):
        return self.fixture.git(*arguments)

    def commit_profile(self):
        self.git("add", "qualification.toml")
        self.git("commit", "-qm", "Alternative profile")

        return self.git("rev-parse", "HEAD")

    def acquire(self, baseline=None):
        return load_baseline_profile(
            self.root,
            self.baseline if baseline is None else baseline,
        )

    def test_baseline_symlink_rejected(self):
        self.path.unlink()
        self.path.symlink_to("README.md")

        revision = self.commit_profile()

        with self.assertRaises(QualificationProfileError):
            self.acquire(revision)

    def test_invalid_baseline_profile_rejected(self):
        self.path.write_text("schema_version = 999\n")

        revision = self.commit_profile()

        with self.assertRaises(QualificationProfileError):
            self.acquire(revision)

    def test_oversized_baseline_profile_rejected(self):
        self.path.write_bytes(
            b"#" * (MAX_PROFILE_BYTES + 1)
        )

        revision = self.commit_profile()

        with self.assertRaises(QualificationProfileError):
            self.acquire(revision)

    def test_non_commit_revision_rejected(self):
        tree = self.git("rev-parse", "HEAD^{tree}")

        with self.assertRaises(QualificationProfileError):
            self.acquire(tree)

    def test_missing_worktree_profile_does_not_change_baseline(self):
        expected = self.acquire()

        self.path.unlink()

        self.assertEqual(self.acquire(), expected)

    def test_symlink_worktree_profile_not_followed(self):
        expected = self.acquire()

        self.path.unlink()
        self.path.symlink_to("README.md")

        self.assertEqual(self.acquire(), expected)

    def test_noncanonical_profile_receipt_rejected(self):
        profile = self.acquire()

        for value in (
            profile.identity,
            profile.identity + "\n\n",
            " " + profile.identity + "\n",
            profile.identity.upper() + "\n",
        ):
            with self.subTest(value=value):
                self.receipt.write_text(value)

                with self.assertRaises(QualificationProfileError):
                    verify_profile_identity(
                        self.directory,
                        profile,
                    )

    def test_directory_profile_receipt_rejected(self):
        self.receipt.mkdir()

        with self.assertRaises(QualificationProfileError):
            verify_profile_identity(
                self.directory,
                self.acquire(),
            )

    def test_dangling_receipt_symlink_not_replaced(self):
        target = self.directory / "missing-target"

        self.receipt.symlink_to(target)

        with self.assertRaises(QualificationProfileError):
            record_profile_identity(
                self.directory,
                self.acquire(),
            )

        self.assertTrue(self.receipt.is_symlink())
        self.assertFalse(target.exists())


if __name__ == "__main__":
    unittest.main()
