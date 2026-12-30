"""Supplementary cached test execution boundaries."""

import runpy
import shlex
import unittest
from pathlib import Path


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "qualification-cache-execution-test.py"
        )
    )
)

KEY = NAMESPACE["KEY"]
SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]

from cache_execution import run_test_gate


class QualificationCacheExecutionBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheExecutionTests"
        ]

        self.fixture = fixture_class(
            "test_cache_miss_executes_and_stores"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.log = self.fixture.log
        self.storage = self.fixture.fixture

    def execute(self, *, acquire=None, execute=None, fresh=False):
        if acquire is None:
            acquire = self.fixture.acquire

        if execute is None:
            execute = self.fixture.execute

        return run_test_gate(
            self.root,
            self.log,
            acquire=acquire,
            execute=execute,
            fresh=fresh,
        )

    def test_invalid_fingerprint_bypasses_cache(self):
        result = self.execute(
            acquire=lambda root: "invalid"
        )

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.assertIsNone(result.key)
        self.assertFalse(result.cache_saved)

    def test_input_acquisition_failure_bypasses_cache(self):
        def acquire(root):
            raise OSError("unavailable input identity")

        result = self.execute(acquire=acquire)

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "executed")
        self.assertFalse(result.cache_saved)

    def test_coverage_changes_during_lookup(self):
        self.assertTrue(self.storage.store())

        calls = []

        def acquire(root):
            calls.append(root)

            if len(calls) == 2:
                self.storage.write(
                    "dist/coverage/index.html",
                    "modified during lookup",
                )

            return KEY

        result = self.execute(acquire=acquire)

        self.assertEqual(result.status, "executed")
        self.assertEqual(
            self.fixture.calls,
            ["verify-tests.sh"],
        )

    def test_failed_fresh_execution_invalidates_cache(self):
        self.assertTrue(self.storage.store())

        self.fixture.exit_code = 1
        self.fixture.output = "FAIL\n"

        result = self.execute(fresh=True)

        self.assertEqual(result.exit_code, 1)
        self.assertFalse(result.cache_saved)
        self.assertIsNone(self.storage.load())

    def test_interrupted_fresh_execution_invalidates_cache(self):
        self.assertTrue(self.storage.store())

        def interrupted(root, log_path):
            raise KeyboardInterrupt

        with self.assertRaises(KeyboardInterrupt):
            self.execute(
                execute=interrupted,
                fresh=True,
            )

        self.assertIsNone(self.storage.load())

    def test_invalid_execution_status(self):
        self.fixture.exit_code = True

        with self.assertRaises(ValueError):
            self.execute()

        self.assertIsNone(self.storage.load())

    def test_missing_execution_log_not_cached(self):
        result = self.execute(
            execute=lambda root, log_path: 0
        )

        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)
        self.assertIsNone(self.storage.load())

    def test_dangling_log_symlink_not_replaced(self):
        self.log.symlink_to(
            self.root / "nonexistent"
        )

        with self.assertRaises(ValueError):
            self.execute()

        self.assertTrue(self.log.is_symlink())
        self.assertEqual(self.fixture.calls, [])

    def test_actual_canonical_process_execution(self):
        script = self.storage.write(
            "scripts/verify-tests.sh",
            "#!/usr/bin/env bash\n"
            + "printf '%s' "
            + shlex.quote(SUCCESS_LOG)
            + "\n",
        )

        script.chmod(0o755)

        result = run_test_gate(
            self.root,
            self.log,
            acquire=lambda root: KEY,
        )

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "executed")
        self.assertTrue(result.cache_saved)
        self.assertEqual(self.log.read_text(), SUCCESS_LOG)

        self.assertIsNotNone(self.storage.load())

    def test_actual_canonical_process_failure(self):
        script = self.storage.write(
            "scripts/verify-tests.sh",
            "#!/usr/bin/env bash\nexit 7\n",
        )

        script.chmod(0o755)

        result = run_test_gate(
            self.root,
            self.log,
            acquire=lambda root: KEY,
        )

        self.assertEqual(result.exit_code, 7)
        self.assertFalse(result.cache_saved)
        self.assertIsNone(self.storage.load())


if __name__ == "__main__":
    unittest.main()
