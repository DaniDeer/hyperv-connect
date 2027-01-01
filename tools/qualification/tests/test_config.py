"""Independent qualification project configuration contracts."""

import tempfile
import unittest
from pathlib import Path

from tools.qualification.config import (
    QualificationProfileError,
    load_profile,
)


ROOT = Path(__file__).resolve().parents[3]

VALID_PROFILE = """
schema_version = 1
evidence_directory = "example-qualification"
go_test_timeout_seconds = 180
go_process_timeout_seconds = 210
gates = ["formatting", "tests", "security"]
fresh_command = ["just", "verify-all"]
cached_command = ["just", "verify-all-cached"]
""".strip() + "\n"


class QualificationProfileTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "qualification.toml"

        self.path.write_text(VALID_PROFILE)

    def valid(self, root=None):
        try:
            return load_profile(
                self.root if root is None else root
            )
        except QualificationProfileError as error:
            self.fail(f"Valid qualification profile rejected: {error}")

    def reject(self, source):
        self.path.write_text(source)

        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_valid_profile(self):
        profile = self.valid()

        self.assertEqual(profile.schema_version, 1)

        self.assertEqual(
            profile.evidence_directory,
            "example-qualification",
        )

        self.assertEqual(
            profile.go_test_timeout_seconds,
            180,
        )

        self.assertEqual(
            profile.go_process_timeout_seconds,
            210,
        )

        self.assertEqual(
            profile.gates,
            ("formatting", "tests", "security"),
        )

        self.assertEqual(
            profile.fresh_command,
            ("just", "verify-all"),
        )

        self.assertEqual(
            profile.cached_command,
            ("just", "verify-all-cached"),
        )

    def test_repository_profile(self):
        profile = self.valid(ROOT)

        self.assertEqual(
            profile.evidence_directory,
            "hvc-qualification",
        )

        self.assertEqual(
            profile.gates,
            (
                "infrastructure-nix",
                "development-toolchain",
                "development-regressions",
                "development-environment",
                "infrastructure-shell",
                "acceptance-python",
                "acceptance-powershell",
                "repository",
                "formatting",
                "code",
                "tests",
                "security",
                "documentation",
            ),
        )

        self.assertEqual(
            profile.fresh_command[-1],
            "verify-all",
        )

        self.assertEqual(
            profile.cached_command[-1],
            "verify-all-cached",
        )

    def test_profile_without_cache(self):
        self.path.write_text(
            VALID_PROFILE.replace(
                'cached_command = ["just", "verify-all-cached"]',
                "cached_command = []",
            )
        )

        profile = self.valid()

        self.assertEqual(
            profile.cached_command,
            (),
        )

    def test_immutable_profile(self):
        profile = self.valid()

        with self.assertRaises(AttributeError):
            profile.evidence_directory = "other-qualification"

        self.assertIsInstance(profile.gates, tuple)
        self.assertIsInstance(profile.fresh_command, tuple)
        self.assertIsInstance(profile.cached_command, tuple)

    def test_invalid_schema_version(self):
        for value in ("0", "2", '"1"', "true"):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        "schema_version = 1",
                        f"schema_version = {value}",
                    )
                )

    def test_missing_and_unknown_fields(self):
        for line in VALID_PROFILE.splitlines():
            with self.subTest(missing=line):
                self.reject(
                    VALID_PROFILE.replace(line + "\n", "")
                )

        self.reject(
            VALID_PROFILE + 'unexpected = "value"\n'
        )

    def test_duplicate_fields(self):
        self.reject(
            VALID_PROFILE + "schema_version = 1\n"
        )

    def test_unsafe_evidence_directory(self):
        for value in (
            "",
            ".git",
            "objects",
            "refs",
            "hooks",
            "../qualification",
            "/tmp/qualification",
            "nested/qualification",
            "qualification-cache",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '"example-qualification"',
                        f'"{value}"',
                    )
                )

    def test_invalid_timeouts(self):
        for field, original, values in (
            (
                "go_test_timeout_seconds",
                "180",
                ("0", "-1", "3601", "true", '"180"'),
            ),
            (
                "go_process_timeout_seconds",
                "210",
                ("0", "179", "180", "7201", "true"),
            ),
        ):
            for value in values:
                with self.subTest(field=field, value=value):
                    self.reject(
                        VALID_PROFILE.replace(
                            f"{field} = {original}",
                            f"{field} = {value}",
                        )
                    )

    def test_invalid_gate_selection(self):
        for value in (
            "[]",
            '["tests", "tests"]',
            '["Tests"]',
            '["../tests"]',
            '["implementation", "security"]',
            "[1]",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '["formatting", "tests", "security"]',
                        value,
                    )
                )

    def test_invalid_fresh_command(self):
        for value in (
            "[]",
            '[""]',
            '["-option"]',
            '["../unsafe"]',
            '["just", ""]',
            '["just", 1]',
            '["just", "invalid\\nargument"]',
            '"just verify-all"',
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '["just", "verify-all"]',
                        value,
                    )
                )

    def test_invalid_cached_command(self):
        for value in (
            '[""]',
            '["-option"]',
            '["just", ""]',
            '["just", "verify-all"]',
            "true",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '["just", "verify-all-cached"]',
                        value,
                    )
                )

    def test_missing_profile(self):
        self.path.unlink()

        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)

    def test_symlink_profile(self):
        target = self.root / "other.toml"

        self.path.rename(target)
        self.path.symlink_to(target)

        with self.assertRaises(QualificationProfileError):
            load_profile(self.root)


if __name__ == "__main__":
    unittest.main()
