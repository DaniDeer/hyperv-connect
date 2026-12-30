"""Independent cached Go test execution regressions."""

import runpy
import sys
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from cache_execution import run_test_gate


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "qualification-cache-storage-test.py"
        )
    )
)

KEY = NAMESPACE["KEY"]
OTHER_KEY = NAMESPACE["OTHER_KEY"]
SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]


class QualificationCacheExecutionTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheStorageTests"
        ]

        self.fixture = fixture_class("test_valid_roundtrip")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.log = self.root / ".git/test-gate.log"

        self.calls = []
        self.keys = [KEY]
        self.exit_code = 0
        self.output = SUCCESS_LOG

    def acquire(self, root):
        self.assertEqual(root, self.root)

        if len(self.keys) > 1:
            return self.keys.pop(0)

        return self.keys[0]

    def execute(self, root, log_path):
        self.assertEqual(root, self.root)
        self.assertEqual(log_path, self.log)

        self.calls.append("verify-tests.sh")

        with log_path.open("x", encoding="utf-8") as stream:
            stream.write(self.output)

        return self.exit_code

    def run_gate(self, *, fresh=False):
        result = run_test_gate(
            self.root,
            self.log,
            acquire=self.acquire,
            execute=self.execute,
            fresh=fresh,
        )

        self.assertIn(result.status, ("executed", "cached"))

        return result

    def test_cache_miss_executes_and_stores(self):
        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.key, KEY)
        self.assertTrue(result.cache_saved)

        self.assertEqual(self.calls, ["verify-tests.sh"])
        self.assertIsNotNone(self.fixture.load())

    def test_cache_hit_skips_execution(self):
        self.assertTrue(self.fixture.store())

        result = self.run_gate()

        self.assertEqual(result.status, "cached")
        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.key, KEY)
        self.assertFalse(result.cache_saved)

        self.assertEqual(self.calls, [])
        self.assertEqual(self.log.read_text(), SUCCESS_LOG)

    def test_fresh_execution_ignores_cache(self):
        self.assertTrue(self.fixture.store())

        result = self.run_gate(fresh=True)

        self.assertEqual(result.status, "executed")
        self.assertEqual(self.calls, ["verify-tests.sh"])
        self.assertTrue(result.cache_saved)

    def test_changed_coverage_executes(self):
        self.assertTrue(self.fixture.store())

        self.fixture.write(
            "dist/coverage/index.html",
            "different coverage",
        )

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(self.calls, ["verify-tests.sh"])
        self.assertTrue(result.cache_saved)

    def test_unqualified_inputs_execute_without_storage(self):
        self.keys = [None]

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertIsNone(result.key)
        self.assertFalse(result.cache_saved)

        self.assertEqual(self.calls, ["verify-tests.sh"])
        self.assertFalse(self.fixture.entry.exists())

    def test_failed_execution_not_cached(self):
        self.exit_code = 1
        self.output = "FAIL\n"

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 1)
        self.assertFalse(result.cache_saved)
        self.assertFalse(self.fixture.entry.exists())

    def test_changed_inputs_during_execution(self):
        self.keys = [KEY, OTHER_KEY]

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)

        self.assertIsNone(self.fixture.load())
        self.assertIsNone(self.fixture.load(OTHER_KEY))

    def test_changed_inputs_during_cache_lookup(self):
        self.assertTrue(self.fixture.store())

        self.keys = [KEY, OTHER_KEY]

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(self.calls, ["verify-tests.sh"])

    def test_invalid_cached_record_executes(self):
        self.assertTrue(self.fixture.store())

        self.fixture.entry.write_text("{invalid json")

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertTrue(result.cache_saved)

    def test_invalid_success_log_not_cached(self):
        self.output = "Incomplete success evidence\n"

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)
        self.assertFalse(self.fixture.entry.exists())

    def test_cache_storage_failure_does_not_fail_gate(self):
        self.fixture.cache.mkdir(parents=True)
        self.fixture.entry.mkdir()

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "executed")
        self.assertFalse(result.cache_saved)

    def test_existing_execution_log_not_replaced(self):
        self.log.write_text("protected evidence\n")

        with self.assertRaises((ValueError, OSError)):
            self.run_gate()

        self.assertEqual(self.calls, [])
        self.assertEqual(
            self.log.read_text(),
            "protected evidence\n",
        )

    def test_interrupted_execution_not_cached(self):
        def interrupted(root, log_path):
            raise KeyboardInterrupt

        with self.assertRaises(KeyboardInterrupt):
            run_test_gate(
                self.root,
                self.log,
                acquire=self.acquire,
                execute=interrupted,
            )

        self.assertFalse(self.fixture.entry.exists())


if __name__ == "__main__":
    unittest.main()
