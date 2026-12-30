"""Supplementary qualification configuration boundaries."""

import hashlib
import os
import runpy
import tempfile
import unittest
from pathlib import Path

from tools.qualification.config import (
    MAX_PROFILE_BYTES,
    QualificationProfileError,
    load_profile,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_config.py"))
)

VALID = FIXTURES["VALID_PROFILE"]


class QualificationProfileBoundaryTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "qualification.toml"

        self.path.write_text(VALID)

    def reject(self, source=None):
        if source is not None:
            self.path.write_text(source)

        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_exact_profile_byte_identity(self):
        profile = load_profile(self.root)

        self.assertEqual(
            profile.identity,
            hashlib.sha256(
                self.path.read_bytes()
            ).hexdigest(),
        )

    def test_comment_changes_profile_identity(self):
        original = load_profile(self.root)

        self.path.write_text(
            VALID + "# Additional comment\n"
        )

        changed = load_profile(self.root)

        self.assertNotEqual(
            original.identity,
            changed.identity,
        )

        self.assertEqual(
            original.gates,
            changed.gates,
        )

    def test_profile_hardlink_rejected(self):
        os.link(
            self.path,
            self.root / "another.toml",
        )

        self.reject()

    def test_profile_directory_rejected(self):
        self.path.unlink()
        self.path.mkdir()

        self.reject()

    def test_profile_fifo_rejected(self):
        self.path.unlink()

        os.mkfifo(self.path)

        self.reject()

    def test_oversized_profile_rejected(self):
        self.reject(
            VALID + "#" * MAX_PROFILE_BYTES
        )

    def test_invalid_utf8_rejected(self):
        self.path.write_bytes(b"\xff\xfe")

        self.reject()

    def test_fresh_only_custom_gate_selection(self):
        self.path.write_text(
            VALID.replace(
                '["formatting", "tests", "security"]',
                '["lint", "integration"]',
            ).replace(
                '["just", "verify-all-cached"]',
                "[]",
            ).replace(
                '"example-qualification"',
                '"qualification"',
            )
        )

        profile = load_profile(self.root)

        self.assertEqual(
            profile.gates,
            ("lint", "integration"),
        )

        self.assertEqual(
            profile.evidence_directory,
            "qualification",
        )

        self.assertEqual(profile.cached_command, ())

    def test_maximum_supported_timeouts(self):
        self.path.write_text(
            VALID.replace(
                "go_test_timeout_seconds = 180",
                "go_test_timeout_seconds = 3600",
            ).replace(
                "go_process_timeout_seconds = 210",
                "go_process_timeout_seconds = 7200",
            )
        )

        profile = load_profile(self.root)

        self.assertEqual(
            profile.go_test_timeout_seconds,
            3600,
        )

        self.assertEqual(
            profile.go_process_timeout_seconds,
            7200,
        )

    def test_whitespace_only_command_argument_rejected(self):
        self.reject(
            VALID.replace(
                '["just", "verify-all"]',
                '["just", "   "]',
            )
        )

    def test_oversized_command_argument_rejected(self):
        self.reject(
            VALID.replace(
                '"verify-all"',
                '"' + "a" * 513 + '"',
            )
        )

    def test_nested_command_argument_rejected(self):
        self.reject(
            VALID.replace(
                '["just", "verify-all"]',
                '["just", ["verify-all"]]',
            )
        )


if __name__ == "__main__":
    unittest.main()
