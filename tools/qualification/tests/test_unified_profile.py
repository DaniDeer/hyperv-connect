"""Independent authoritative gate configuration regressions."""

import hashlib
import subprocess
import tempfile
import unittest
from pathlib import Path

from tools.qualification.config import (
    QualificationProfileError,
    load_profile,
)
from tools.qualification.profile_binding import load_baseline_profile


PROFILE = b"""schema_version = 2
evidence_directory = "example-qualification"
go_test_timeout_seconds = 180
go_process_timeout_seconds = 210
fresh_command = ["just", "verify-all"]
cached_command = ["just", "verify-all-cached"]
"""

MANIFEST = b"""schema_version = 1

[[gates]]
id = "shell"
package = "infrastructure"
script = "scripts/verify-shell.sh"
cache = "local"

[[gates]]
id = "tests"
package = "product"
script = "scripts/verify-tests.sh"
cache = "never"
"""


class UnifiedProfileTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)

        self.profile = self.root / "qualification.toml"
        self.manifest = self.root / "quality-gates.toml"

        self.profile.write_bytes(PROFILE)
        self.manifest.write_bytes(MANIFEST)

    def valid(self):
        try:
            return load_profile(self.root)
        except QualificationProfileError as error:
            self.fail(str(error))

    def git(self, *arguments):
        return subprocess.run(
            ["git", "-C", str(self.root), *arguments],
            check=True,
            capture_output=True,
            text=True,
        ).stdout.strip()

    def commit(self):
        self.git("init", "-q")
        self.git("add", "--all")
        self.git(
            "-c", "user.name=Qualification",
            "-c", "user.email=qualification@example.invalid",
            "-c", "commit.gpgsign=false",
            "-c", "core.hooksPath=/dev/null",
            "commit", "-qm", "Declare profile",
        )
        return self.git("rev-parse", "HEAD")

    def test_manifest_order(self):
        self.assertEqual(self.valid().gates, ("shell", "tests"))

    def test_manifest_cache_authorization(self):
        self.assertEqual(self.valid().cached_gates, ("shell",))

    def test_exact_combined_identity(self):
        expected = hashlib.sha256(
            b"qualification-profile-v2\0"
            + hashlib.sha256(PROFILE).digest()
            + hashlib.sha256(MANIFEST).digest()
        ).hexdigest()

        self.assertEqual(self.valid().identity, expected)

    def test_manifest_comment_changes_identity(self):
        original = self.valid()
        self.manifest.write_bytes(MANIFEST + b"\n# changed\n")
        self.assertNotEqual(original.identity, self.valid().identity)

    def test_committed_manifest_authoritative(self):
        baseline = self.commit()

        try:
            original = load_baseline_profile(self.root, baseline)
        except QualificationProfileError as error:
            self.fail(str(error))

        self.manifest.write_bytes(
            MANIFEST.replace(b'"local"', b'"never"')
        )

        self.assertEqual(
            load_baseline_profile(self.root, baseline),
            original,
        )

    def test_missing_manifest_rejected(self):
        self.manifest.unlink()
        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_duplicate_gate_selection_rejected(self):
        self.profile.write_bytes(PROFILE + b'gates = ["shell"]\n')
        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_duplicate_cache_selection_rejected(self):
        self.profile.write_bytes(
            PROFILE + b'generic_cached_gates = ["shell"]\n'
        )
        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_manifest_symlink_rejected(self):
        other = self.root / "other.toml"
        self.manifest.rename(other)
        self.manifest.symlink_to(other)

        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_disabled_runner_cache(self):
        self.profile.write_bytes(
            PROFILE.replace(
                b'["just", "verify-all-cached"]',
                b"[]",
            )
        )
        self.assertEqual(self.valid().cached_gates, ())

    def test_legacy_identity_unchanged(self):
        legacy = PROFILE.replace(
            b"schema_version = 2",
            b"schema_version = 1",
        ) + b'gates = ["tests"]\n'

        self.profile.write_bytes(legacy)
        self.manifest.unlink()

        self.assertEqual(
            self.valid().identity,
            hashlib.sha256(legacy).hexdigest(),
        )
