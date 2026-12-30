"""Independent declarative cache profile contracts."""

import importlib
import importlib.util
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

VALID_PROFILE = """
schema_version = 1
artifact_prefix = "example-project"
cache_directory = "example-qualification-cache"
coverage_directory = "reports/coverage"

blocked_environment_prefixes = ["EXAMPLE_TEST_"]
retained_ignored_roots = ["research/previous"]
distribution_roots = ["research"]
"""


class CacheProfileTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "qualification-cache.toml"

    def module(self):
        name = "tools.qualification_cache.config"

        self.assertIsNotNone(importlib.util.find_spec(name))

        return importlib.import_module(name)

    def read(self, content):
        self.path.write_text(content, encoding="utf-8")

        return self.module().load_profile(self.root)

    def reject(self, content):
        module = self.module()

        with self.assertRaises(module.CacheProfileError):
            self.read(content)

    def test_valid_profile(self):
        profile = self.read(VALID_PROFILE)

        self.assertEqual(profile.schema_version, 1)
        self.assertEqual(profile.artifact_prefix, "example-project")
        self.assertEqual(
            profile.cache_directory,
            "example-qualification-cache",
        )
        self.assertEqual(
            profile.coverage_directory,
            "reports/coverage",
        )
        self.assertEqual(
            profile.blocked_environment_prefixes,
            ("EXAMPLE_TEST_",),
        )
        self.assertEqual(
            profile.retained_ignored_roots,
            ("research/previous",),
        )
        self.assertEqual(
            profile.distribution_roots,
            ("research",),
        )

    def test_repository_profile(self):
        profile = self.module().load_profile(ROOT)

        self.assertEqual(
            profile.artifact_prefix,
            "hyperv-connect",
        )
        self.assertEqual(
            profile.coverage_directory,
            "dist/coverage",
        )

    def test_empty_research_roots(self):
        profile = self.read(
            VALID_PROFILE.replace(
                '["research/previous"]',
                "[]",
            ).replace(
                '["research"]',
                "[]",
            )
        )

        self.assertEqual(profile.retained_ignored_roots, ())
        self.assertEqual(profile.distribution_roots, ())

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
        self.reject(
            VALID_PROFILE.replace(
                'artifact_prefix = "example-project"',
                "",
            )
        )

        self.reject(
            VALID_PROFILE + "\nunknown_option = true\n"
        )

    def test_duplicate_fields(self):
        self.reject(
            VALID_PROFILE + "\nschema_version = 1\n"
        )

    def test_unsafe_cache_directory(self):
        for value in (
            "objects",
            "refs",
            ".git",
            "../qualification-cache",
            "/tmp/qualification-cache",
            "nested/qualification-cache",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        "example-qualification-cache",
                        value,
                    )
                )

    def test_unsafe_coverage_paths(self):
        for value in (
            "../coverage",
            "/tmp/coverage",
            ".git/coverage",
            "reports/../coverage",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        "reports/coverage",
                        value,
                    )
                )

    def test_invalid_environment_prefixes(self):
        for value in (
            "[]",
            '[""]',
            '["*"]',
            '["example_"]',
            '["EXAMPLE_TEST_", "EXAMPLE_TEST_"]',
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '["EXAMPLE_TEST_"]',
                        value,
                    )
                )

    def test_missing_profile(self):
        module = self.module()

        with self.assertRaises(module.CacheProfileError):
            module.load_profile(self.root)

    def test_symlink_profile(self):
        module = self.module()

        target = self.root / "other.toml"
        target.write_text(VALID_PROFILE)

        self.path.symlink_to(target)

        with self.assertRaises(module.CacheProfileError):
            module.load_profile(self.root)


if __name__ == "__main__":
    unittest.main()
