"""Profile-controlled cache isolation boundaries."""

import runpy
import unittest
from pathlib import Path

from tools.qualification_cache.storage import load_success, store_success


BINDING = runpy.run_path(
    str(Path(__file__).with_name("test_config_binding.py"))
)


class CacheProfileBindingBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = BINDING["CacheProfileBindingTests"]

        self.fixture = fixture_class(
            "test_configured_coverage_and_storage"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.key = BINDING["KEY"]
        self.log = BINDING["SUCCESS_LOG"]

    def store(self):
        return store_success(
            self.root,
            self.key,
            self.log,
            0,
        )

    def test_invalid_profile_prevents_existing_cache_reuse(self):
        self.fixture.coverage("reports/coverage")

        self.assertTrue(self.store())

        self.fixture.profile.write_text("invalid-profile")

        self.assertIsNone(load_success(self.root, self.key))
        self.assertFalse(self.store())

    def test_configured_coverage_not_part_of_input_identity(self):
        self.fixture.ignore("/reports/")
        self.fixture.coverage("reports/coverage")

        original = self.fixture.fixture.key()

        self.fixture.fixture.write(
            "reports/coverage/summary.txt",
            "generated report changed",
        )

        self.assertEqual(original, self.fixture.fixture.key())

    def test_unknown_ignored_input_still_disables_cache(self):
        self.fixture.ignore("/research/")

        self.fixture.fixture.write(
            "research/unqualified/input.txt",
            "external input",
        )

        self.assertIsNone(self.fixture.fixture.observe())

    def test_retained_root_rejects_similar_prefix(self):
        self.fixture.ignore("/research/")

        self.fixture.fixture.write(
            "research/previous-foreign/input.txt",
            "unqualified external input",
        )

        self.assertIsNone(self.fixture.fixture.observe())

    def test_configured_cache_directory_rejects_symlink(self):
        self.fixture.coverage("reports/coverage")

        destination = self.root / "foreign-cache"
        destination.mkdir()

        cache = self.root / ".git/example-qualification-cache"

        cache.symlink_to(
            destination,
            target_is_directory=True,
        )

        self.assertFalse(self.store())
        self.assertEqual(list(destination.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
