"""Native race execution and package evidence regressions."""

import io
import unittest
from unittest.mock import patch

from test_race_evidence import PACKAGE, valid_log

from tools.qualification_cache.gate_storage import CachedGateResult
from tools.qualification_cache.race_runner import (
    split_package_logs,
    run_race,
)


OTHER = "example.org/project/internal/other"
KEY = "a" * 64
MODULE = "tools.qualification_cache.race_runner"

RAW = (
    "=== RUN   TestExample\n"
    "--- PASS: TestExample (0.01s)\n"
    "PASS\n"
    f"ok  \t{PACKAGE}\t1.0s\n"
    f"?   \t{OTHER}\t[no test files]\n"
)


class RaceLogTests(unittest.TestCase):

    def test_native_package_output(self):
        logs = split_package_logs(RAW, (PACKAGE, OTHER))
        self.assertIn(PACKAGE, logs)
        self.assertIn("=== RUN", logs[PACKAGE])
        self.assertNotIn(OTHER, logs)

    def test_missing_package_rejected(self):
        self.assertIsNone(
            split_package_logs(RAW, (PACKAGE, OTHER, "missing"))
        )

    def test_duplicate_completion_rejected(self):
        self.assertIsNone(
            split_package_logs(RAW + RAW, (PACKAGE, OTHER))
        )

    def test_native_cached_output_rejected(self):
        self.assertIsNone(
            split_package_logs(
                RAW.replace("1.0s", "(cached)"),
                (PACKAGE, OTHER),
            )
        )


class RaceRunnerTests(unittest.TestCase):

    def setUp(self):
        self.output = io.BytesIO()

        patches = {
            "_repository": ".",
            "_package_list": (PACKAGE, OTHER),
            "acquire_package_keys": {PACKAGE: KEY},
            "load_package_success": None,
            "_run_native": (0, RAW),
            "_convert_package": valid_log(),
            "store_package_success": True,
        }

        for name, result in patches.items():
            mock = patch(f"{MODULE}.{name}", return_value=result)
            setattr(self, name, mock.start())
            self.addCleanup(mock.stop)

    def test_cold_execution_preserves_native_command(self):
        self.assertEqual(run_race(".", self.output), 0)

        self._run_native.assert_called_once_with(
            ".", ("./...",), self.output
        )

        self.store_package_success.assert_called_once_with(
            ".", PACKAGE, KEY, valid_log(), 0
        )

    def test_hit_excludes_only_qualified_package(self):
        self.load_package_success.return_value = CachedGateResult(
            "race-packages", KEY, valid_log(), "b" * 64
        )

        self._run_native.return_value = (0, "")

        self.assertEqual(run_race(".", self.output), 0)

        self._run_native.assert_called_once_with(
            ".", (OTHER,), self.output
        )

        self.assertIn(
            b"RACE-PACKAGE-CACHE-EVIDENCE:",
            self.output.getvalue(),
        )

    def test_ineligible_runtime_executes_everything(self):
        self.acquire_package_keys.return_value = {}

        self.assertEqual(run_race(".", self.output), 0)

        self._run_native.assert_called_once_with(
            ".", ("./...",), self.output
        )

        self.store_package_success.assert_not_called()

    def test_changed_hit_identity_fails_closed(self):
        self.load_package_success.return_value = CachedGateResult(
            "race-packages", KEY, valid_log(), "b" * 64
        )

        self.acquire_package_keys.side_effect = [
            {PACKAGE: KEY},
            {PACKAGE: "c" * 64},
        ]

        self.assertNotEqual(run_race(".", self.output), 0)
        self.store_package_success.assert_not_called()

    def test_failed_execution_not_stored(self):
        self._run_native.return_value = (1, RAW)

        self.assertEqual(run_race(".", self.output), 1)
        self.store_package_success.assert_not_called()
