"""Independent declarative cache profile integration contracts."""

import runpy
import unittest
from pathlib import Path

from tools.qualification_cache.execution import run_test_gate
from tools.qualification_cache.storage import load_success, store_success


ROOT = Path(__file__).resolve().parents[3]
TESTS = Path(__file__).parent

INPUTS = runpy.run_path(str(TESTS / "test_inputs.py"))
STORAGE = runpy.run_path(str(TESTS / "test_storage.py"))
CONFIG = runpy.run_path(str(TESTS / "test_config.py"))

PROFILE = CONFIG["VALID_PROFILE"]
KEY = STORAGE["KEY"]
SUCCESS_LOG = STORAGE["SUCCESS_LOG"]

COVERAGE_FILES = (
    "coverage.out",
    "summary.txt",
    "index.html",
)


class CacheProfileBindingTests(unittest.TestCase):

    def setUp(self):
        fixture_class = INPUTS["QualificationCacheInputsTests"]

        self.fixture = fixture_class("test_valid_fingerprint")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.profile = self.root / "qualification-cache.toml"

        self.profile.write_text(PROFILE)

    def ignore(self, pattern):
        with (self.root / ".gitignore").open("a") as stream:
            stream.write(pattern + "\n")

    def coverage(self, directory):
        for name in COVERAGE_FILES:
            self.fixture.write(
                f"{directory}/{name}",
                f"qualified coverage: {name}",
            )

    def test_missing_profile_disables_fingerprint(self):
        self.profile.unlink()

        self.assertIsNone(self.fixture.observe())

    def test_invalid_profile_disables_fingerprint(self):
        self.profile.write_text("invalid-profile")

        self.assertIsNone(self.fixture.observe())

    def test_profile_changes_invalidate_identity(self):
        original = self.fixture.key()

        self.profile.write_text(
            PROFILE.replace(
                "example-project",
                "another-project",
            )
        )

        self.assertNotEqual(original, self.fixture.key())

    def test_configured_external_environment(self):
        self.fixture.environment["EXAMPLE_TEST_EXTERNAL"] = "1"

        self.assertIsNone(self.fixture.observe())

    def test_configured_project_artifacts(self):
        path = "dist/example-project-host-diag-abcdef0.exe"

        self.fixture.write(path, "retained diagnostic artifact")
        original = self.fixture.key()

        self.fixture.write(path, "changed diagnostic artifact")

        self.assertNotEqual(original, self.fixture.key())

    def test_configured_retained_research(self):
        self.ignore("/research/")

        path = "research/previous/data.txt"

        self.fixture.write(path, "retained research artifact")
        original = self.fixture.key()

        self.fixture.write(path, "changed research artifact")

        self.assertNotEqual(original, self.fixture.key())

    def test_configured_distribution_root(self):
        self.ignore("/research/")

        path = "research/network-test/dist/host.exe"

        self.fixture.write(path, "retained experiment binary")
        original = self.fixture.key()

        self.fixture.write(path, "changed experiment binary")

        self.assertNotEqual(original, self.fixture.key())

    def test_configured_acceptance_archive(self):
        original = self.fixture.key()

        self.fixture.write(
            "dist/example-project-acceptance-abcdef0.tar.gz",
            "generated acceptance archive",
        )

        self.assertEqual(original, self.fixture.key())

    def test_configured_coverage_and_storage(self):
        self.ignore("/reports/")
        self.coverage("reports/coverage")

        self.assertTrue(
            store_success(
                self.root,
                KEY,
                SUCCESS_LOG,
                0,
            )
        )

        self.assertTrue(
            (
                self.root
                / ".git/example-qualification-cache/tests"
                / f"{KEY}.json"
            ).is_file()
        )

        self.assertIsNotNone(load_success(self.root, KEY))

        self.fixture.write(
            "reports/coverage/summary.txt",
            "changed coverage",
        )

        self.assertIsNone(load_success(self.root, KEY))

    def test_invalid_profile_preserves_fresh_execution(self):
        self.profile.write_text("invalid-profile")
        self.coverage("dist/coverage")

        calls = []

        def acquire(_root):
            return self.fixture.observe()

        def execute(root, log):
            calls.append(root)
            log.write_text(SUCCESS_LOG)
            return 0

        result = run_test_gate(
            self.root,
            self.root / "execution.log",
            acquire=acquire,
            execute=execute,
        )

        self.assertEqual(calls, [self.root])
        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertIsNone(result.key)
        self.assertFalse(result.cache_saved)


if __name__ == "__main__":
    unittest.main()
