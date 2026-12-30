"""Independent qualification cache storage regressions."""

import json
import runpy
import sys
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from tools.qualification_cache.storage import load_success, store_success


FIXTURE_NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_inputs.py"
        )
    )
)

KEY = "a" * 64
OTHER_KEY = "b" * 64

SUCCESS_LOG = (
    "=== Race-enabled regression ===\n"
    "PASS\n"
    "=== Coverage collection ===\n"
    "=== Coverage summary ===\n"
    "total: 95.0%\n"
    "=== HTML coverage report ===\n"
    "All Go test checks passed.\n"
)

COVERAGE_FILES = (
    "coverage.out",
    "summary.txt",
    "index.html",
)


class QualificationCacheStorageTests(unittest.TestCase):

    def setUp(self):
        fixture_class = FIXTURE_NAMESPACE[
            "QualificationCacheInputsTests"
        ]

        self.fixture = fixture_class("test_valid_fingerprint")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.write = self.fixture.write

        self.cache = (
            self.root
            / ".git/hvc-qualification-cache/tests"
        )

        self.entry = self.cache / f"{KEY}.json"

        for name in COVERAGE_FILES:
            self.write(
                f"dist/coverage/{name}",
                f"qualified {name}\n",
            )

    def store(self, key=KEY, log=SUCCESS_LOG, exit_code=0):
        return store_success(
            self.root,
            key,
            log,
            exit_code,
        )

    def load(self, key=KEY):
        return load_success(self.root, key)

    def test_valid_roundtrip(self):
        self.assertTrue(self.store())

        result = self.load()

        self.assertIsNotNone(result)
        self.assertEqual(result.key, KEY)
        self.assertEqual(result.log, SUCCESS_LOG)
        self.assertEqual(set(result.coverage), set(COVERAGE_FILES))

        for digest in result.coverage.values():
            self.assertRegex(digest, r"^[0-9a-f]{64}$")

    def test_independent_cache_keys(self):
        self.assertTrue(self.store())
        self.assertIsNone(self.load(OTHER_KEY))

        self.assertTrue(
            self.store(
                key=OTHER_KEY,
                log=SUCCESS_LOG.replace("95.0%", "96.0%"),
            )
        )

        self.assertEqual(self.load().log, SUCCESS_LOG)
        self.assertIn("96.0%", self.load(OTHER_KEY).log)

    def test_changed_coverage_invalidates_result(self):
        self.assertTrue(self.store())

        self.write("dist/coverage/summary.txt", "modified")

        self.assertIsNone(self.load())

    def test_missing_coverage_invalidates_result(self):
        self.assertTrue(self.store())

        (self.root / "dist/coverage/index.html").unlink()

        self.assertIsNone(self.load())

    def test_refresh_successful_result(self):
        self.assertTrue(self.store())

        original = self.load()

        self.write(
            "dist/coverage/summary.txt",
            "updated coverage",
        )

        self.assertIsNone(self.load())

        updated = SUCCESS_LOG.replace("95.0%", "97.0%")

        self.assertTrue(self.store(log=updated))

        result = self.load()

        self.assertIsNotNone(result)
        self.assertEqual(result.log, updated)
        self.assertNotEqual(
            original.coverage,
            result.coverage,
        )

    def test_failed_execution_preserves_success(self):
        self.assertTrue(self.store())

        self.assertFalse(
            self.store(log="FAIL\n", exit_code=1)
        )

        self.assertEqual(self.load().log, SUCCESS_LOG)

    def test_changed_log_invalidates_result(self):
        self.assertTrue(self.store())

        record = json.loads(self.entry.read_text())

        record["log"] = SUCCESS_LOG.replace(
            "95.0%",
            "99.0%",
        )

        self.entry.write_text(json.dumps(record))

        self.assertIsNone(self.load())

    def test_missing_cache_entry(self):
        self.assertIsNone(self.load())

    def test_failed_execution_not_recorded(self):
        self.assertFalse(self.store(exit_code=1))
        self.assertFalse(self.entry.exists())
        self.assertIsNone(self.load())

    def test_incomplete_execution_not_recorded(self):
        self.assertFalse(
            self.store(log="PASS\n")
        )

        self.assertFalse(self.entry.exists())

    def test_nonfinal_completion_not_recorded(self):
        self.assertFalse(
            self.store(log=SUCCESS_LOG + "FAIL\n")
        )

        self.assertFalse(self.entry.exists())

    def test_missing_coverage_not_recorded(self):
        (self.root / "dist/coverage/index.html").unlink()

        self.assertFalse(self.store())
        self.assertFalse(self.entry.exists())

    def test_empty_coverage_not_recorded(self):
        self.write("dist/coverage/summary.txt", "")

        self.assertFalse(self.store())
        self.assertFalse(self.entry.exists())

    def test_invalid_key(self):
        for key in ("", "a" * 63, "A" * 64, "../../escaped"):
            with self.subTest(key=key):
                self.assertFalse(self.store(key=key))
                self.assertIsNone(self.load(key))

    def test_symlink_coverage_not_recorded(self):
        path = self.root / "dist/coverage/coverage.out"
        path.unlink()
        path.symlink_to(self.root / "go.mod")

        self.assertFalse(self.store())
        self.assertFalse(self.entry.exists())

    def test_symlink_cache_directory_not_used(self):
        destination = self.root / "foreign-cache"
        destination.mkdir()

        self.cache.parent.symlink_to(destination)

        self.assertFalse(self.store())
        self.assertIsNone(self.load())
        self.assertFalse(any(destination.iterdir()))

    def test_symlink_cache_entry_not_used(self):
        destination = self.write(
            "foreign-evidence.txt",
            "preserve this evidence",
        )

        self.cache.mkdir(parents=True)
        self.entry.symlink_to(destination)

        self.assertFalse(self.store())
        self.assertIsNone(self.load())

        self.assertEqual(
            destination.read_text(),
            "preserve this evidence",
        )


if __name__ == "__main__":
    unittest.main()
