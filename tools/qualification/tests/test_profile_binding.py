"""Independent baseline and session profile identity contracts."""

import hashlib
import runpy
import unittest
from pathlib import Path

from tools.qualification.config import (
    QualificationProfileError,
    load_profile,
)
from tools.qualification.profile_binding import (
    load_baseline_profile,
    record_profile_identity,
    verify_profile_identity,
)


DIRECTORY = Path(__file__).parent

CONFIG = runpy.run_path(
    str(DIRECTORY / "test_config.py")
)

REPOSITORY = runpy.run_path(
    str(DIRECTORY / "test_repository.py")
)

VALID = CONFIG["VALID_PROFILE"]


class QualificationProfileBindingTests(unittest.TestCase):

    def setUp(self):
        self.fixture = REPOSITORY[
            "QualificationRepositoryTests"
        ]("test_baseline_valid")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.original_baseline = self.fixture.baseline

        self.path = self.root / "qualification.toml"
        self.path.write_text(VALID)

        self.git("add", "qualification.toml")

        self.git(
            "commit",
            "-qm",
            "Declare qualification profile",
        )

        self.baseline = self.git("rev-parse", "HEAD")

        self.directory = (
            self.root / ".git/profile-binding-fixture"
        )

        self.directory.mkdir()

        self.receipt = self.directory / "profile.sha256"

    def git(self, *arguments):
        return self.fixture.git(*arguments)

    def acquire(self, baseline=None):
        try:
            return load_baseline_profile(
                self.root,
                self.baseline if baseline is None else baseline,
            )
        except QualificationProfileError as error:
            self.fail(f"Valid baseline profile rejected: {error}")

    def verify(self, profile):
        try:
            verify_profile_identity(self.directory, profile)

        except QualificationProfileError as error:
            self.fail(f"Valid profile identity rejected: {error}")

    def test_committed_baseline_profile(self):
        profile = self.acquire()

        self.assertEqual(
            profile.identity,
            hashlib.sha256(
                VALID.encode("utf-8")
            ).hexdigest(),
        )

        self.assertEqual(
            profile.evidence_directory,
            "example-qualification",
        )

        self.assertEqual(
            profile,
            load_profile(self.root),
        )

    def test_working_profile_cannot_change_baseline_policy(self):
        self.path.write_text(
            VALID.replace(
                "go_test_timeout_seconds = 180",
                "go_test_timeout_seconds = 120",
            )
        )

        profile = self.acquire()

        self.assertEqual(
            profile.go_test_timeout_seconds,
            180,
        )

        self.assertEqual(
            load_profile(self.root).go_test_timeout_seconds,
            120,
        )

    def test_new_commit_establishes_new_profile(self):
        original = self.acquire()

        self.path.write_text(
            VALID.replace(
                "go_test_timeout_seconds = 180",
                "go_test_timeout_seconds = 120",
            )
        )

        self.git("add", "qualification.toml")

        self.git(
            "commit",
            "-qm",
            "Update qualification policy",
        )

        revision = self.git("rev-parse", "HEAD")

        changed = self.acquire(revision)

        self.assertNotEqual(
            original.identity,
            changed.identity,
        )

        self.assertEqual(
            changed.go_test_timeout_seconds,
            120,
        )

        self.assertEqual(
            self.acquire(self.baseline),
            original,
        )

    def test_missing_baseline_profile_rejected(self):
        with self.assertRaises(QualificationProfileError):
            load_baseline_profile(
                self.root,
                self.original_baseline,
            )

    def test_invalid_baseline_revision_rejected(self):
        for revision in (
            "HEAD",
            "../qualification.toml",
            "0" * 40,
        ):
            with self.subTest(revision=revision):
                with self.assertRaises(QualificationProfileError):
                    load_baseline_profile(
                        self.root,
                        revision,
                    )

    def test_record_profile_identity(self):
        profile = load_profile(self.root)

        try:
            record_profile_identity(
                self.directory,
                profile,
            )

        except QualificationProfileError as error:
            self.fail(f"Profile identity recording failed: {error}")

        self.assertEqual(
            self.receipt.read_text(),
            profile.identity + "\n",
        )

    def test_verify_profile_identity(self):
        profile = load_profile(self.root)

        self.receipt.write_text(
            profile.identity + "\n"
        )

        self.verify(profile)

    def test_changed_profile_identity_rejected(self):
        profile = load_profile(self.root)

        self.receipt.write_text(
            "0" * 64 + "\n"
        )

        with self.assertRaises(QualificationProfileError):
            verify_profile_identity(
                self.directory,
                profile,
            )

    def test_missing_profile_identity_rejected(self):
        with self.assertRaises(QualificationProfileError):
            verify_profile_identity(
                self.directory,
                load_profile(self.root),
            )

    def test_existing_profile_identity_not_replaced(self):
        self.receipt.write_text("Protected identity\n")

        with self.assertRaises(QualificationProfileError):
            record_profile_identity(
                self.directory,
                load_profile(self.root),
            )

        self.assertEqual(
            self.receipt.read_text(),
            "Protected identity\n",
        )

    def test_symlink_profile_identity_rejected(self):
        profile = load_profile(self.root)

        target = self.directory / "foreign.sha256"

        target.write_text(
            profile.identity + "\n"
        )

        self.receipt.symlink_to(target)

        with self.assertRaises(QualificationProfileError):
            verify_profile_identity(
                self.directory,
                profile,
            )


if __name__ == "__main__":
    unittest.main()
