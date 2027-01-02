"""Independent race package evidence regressions."""

import json
import unittest
from unittest.mock import patch

from tools.development_support.race_evidence import (
    validate_race_package_log,
)
from tools.qualification_cache.race_storage import (
    load_package_success,
    store_package_success,
)
from tools.qualification_cache.gate_storage import CachedGateResult


PACKAGE = "example.org/project/internal/example"
KEY = "a" * 64


def event(action, test=None, **fields):
    result = {
        "Action": action,
        "Package": PACKAGE,
        **fields,
    }
    if test is not None:
        result["Test"] = test
    return json.dumps(result) + "\n"


def valid_log():
    result = event("start")
    for _ in range(3):
        result += event("run", "TestExample")
        result += event(
            "output", "TestExample", Output="example\n"
        )
        result += event("pass", "TestExample", Elapsed=0.1)
    return result + event("pass", Elapsed=1.0)


class RaceEvidenceTests(unittest.TestCase):

    def test_complete_repeated_execution(self):
        self.assertTrue(
            validate_race_package_log(PACKAGE, valid_log())
        )

    def test_nested_and_parallel_tests(self):
        result = valid_log().replace(
            event("pass", "TestExample", Elapsed=0.1),
            event("run", "TestExample/child")
            + event("pause", "TestExample/child")
            + event("cont", "TestExample/child")
            + event("pass", "TestExample/child", Elapsed=0.1)
            + event("pass", "TestExample", Elapsed=0.1),
        )
        self.assertTrue(
            validate_race_package_log(PACKAGE, result)
        )

    def test_other_package_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE + "/other", valid_log()
            )
        )

    def test_missing_package_completion(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE,
                valid_log().removesuffix(event("pass", Elapsed=1.0)),
            )
        )

    def test_incomplete_repetitions(self):
        result = (
            event("start")
            + event("run", "TestExample")
            + event("pass", "TestExample", Elapsed=0.1)
            + event("pass", Elapsed=1.0)
        )
        self.assertFalse(
            validate_race_package_log(PACKAGE, result)
        )

    def test_failed_execution_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE,
                valid_log().replace('"pass"', '"fail"', 1),
            )
        )

    def test_unfinished_test_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE,
                valid_log().replace(
                    event("pass", Elapsed=1.0),
                    event("run", "TestUnfinished")
                    + event("pass", Elapsed=1.0),
                ),
            )
        )

    def test_duplicate_completion_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE, valid_log() + event("pass")
            )
        )

    def test_malformed_event_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE, event("start") + "{invalid}\n"
            )
        )

    def test_duplicate_json_fields_rejected(self):
        result = valid_log().replace(
            '"Action": "start"',
            '"Action": "fail", "Action": "start"',
        )
        self.assertFalse(
            validate_race_package_log(PACKAGE, result)
        )

    def test_package_skip_rejected(self):
        self.assertFalse(
            validate_race_package_log(
                PACKAGE, event("start") + event("skip")
            )
        )

    def test_native_cached_output_rejected(self):
        result = valid_log().replace(
            event("pass", Elapsed=1.0),
            event("output", Output="ok\tpackage\t(cached)\n")
            + event("pass", Elapsed=1.0),
        )
        self.assertFalse(
            validate_race_package_log(PACKAGE, result)
        )

    def test_duplicate_test_start_rejected(self):
        result = valid_log().replace(
            event("run", "TestExample"),
            event("run", "TestExample") * 2,
        )
        self.assertFalse(
            validate_race_package_log(PACKAGE, result)
        )


class RaceStorageTests(unittest.TestCase):

    @patch(
        "tools.qualification_cache.race_storage.store_gate_success",
        return_value=True,
    )
    def test_successful_storage(self, store):
        self.assertTrue(
            store_package_success(".", PACKAGE, KEY, valid_log(), 0)
        )
        store.assert_called_once_with(
            ".", "race-packages", KEY, valid_log(), 0
        )

    @patch("tools.qualification_cache.race_storage.store_gate_success")
    def test_failed_command_not_stored(self, store):
        self.assertFalse(
            store_package_success(".", PACKAGE, KEY, valid_log(), 1)
        )
        store.assert_not_called()

    @patch("tools.qualification_cache.race_storage.store_gate_success")
    def test_invalid_log_not_stored(self, store):
        self.assertFalse(
            store_package_success(".", PACKAGE, KEY, "PASS\n", 0)
        )
        store.assert_not_called()

    @patch("tools.qualification_cache.race_storage.load_gate_success")
    def test_successful_acquisition(self, load):
        record = CachedGateResult(
            "race-packages", KEY, valid_log(), "b" * 64
        )
        load.return_value = record
        self.assertEqual(
            load_package_success(".", PACKAGE, KEY), record
        )

    @patch("tools.qualification_cache.race_storage.load_gate_success")
    def test_invalid_record_not_reused(self, load):
        load.return_value = CachedGateResult(
            "race-packages", KEY, "PASS\n", "b" * 64
        )
        self.assertIsNone(
            load_package_success(".", PACKAGE, KEY)
        )

    @patch("tools.qualification_cache.race_storage.load_gate_success")
    def test_other_package_not_reused(self, load):
        load.return_value = CachedGateResult(
            "race-packages", KEY, valid_log(), "b" * 64
        )
        self.assertIsNone(
            load_package_success(".", PACKAGE + "/other", KEY)
        )


if __name__ == "__main__":
    unittest.main()
