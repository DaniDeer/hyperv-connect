"""Supplementary qualification cache storage boundaries."""

import hashlib
import json
import os
import runpy
import unittest
from pathlib import Path
from unittest.mock import patch


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_storage.py"
        )
    )
)

SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]

from tools.qualification_cache import storage as cache_storage


class QualificationCacheStorageBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE["QualificationCacheStorageTests"]

        self.fixture = fixture_class("test_valid_roundtrip")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.entry = self.fixture.entry
        self.store = self.fixture.store
        self.load = self.fixture.load

    def mutate(self, change):
        self.assertTrue(self.store())

        record = json.loads(self.entry.read_text())
        change(record)

        self.entry.write_text(json.dumps(record))

    def test_boolean_exit_status(self):
        self.assertFalse(self.store(exit_code=False))
        self.assertFalse(self.entry.exists())

    def test_duplicate_completion(self):
        self.assertFalse(
            self.store(log=SUCCESS_LOG + SUCCESS_LOG)
        )

    def test_missing_log_stage(self):
        log = SUCCESS_LOG.replace(
            "=== Coverage collection ===\n",
            "",
        )

        self.assertFalse(self.store(log=log))

    def test_unknown_record_field(self):
        self.mutate(
            lambda record: record.update({"unknown": True})
        )

        self.assertIsNone(self.load())

    def test_wrong_schema_version(self):
        self.mutate(
            lambda record: record.update({"schemaVersion": True})
        )

        self.assertIsNone(self.load())

    def test_wrong_record_key(self):
        self.mutate(
            lambda record: record.update({"key": "b" * 64})
        )

        self.assertIsNone(self.load())

    def test_duplicate_json_key(self):
        self.assertTrue(self.store())

        original = self.entry.read_text().rstrip()

        duplicate = (
            original[:-1]
            + ',"schemaVersion":1}'
        )

        self.entry.write_text(duplicate)

        self.assertIsNone(self.load())

    def test_invalid_log_with_matching_digest(self):
        log = "All Go test checks passed.\n"

        self.mutate(
            lambda record: record.update({
                "log": log,
                "logSHA256": hashlib.sha256(
                    log.encode()
                ).hexdigest(),
            })
        )

        self.assertIsNone(self.load())

    def test_corrupt_record_replaced_by_success(self):
        self.assertTrue(self.store())

        self.entry.write_text("{invalid json")

        self.assertIsNone(self.load())
        self.assertTrue(self.store())
        self.assertIsNotNone(self.load())

    def test_failed_atomic_publication(self):
        self.assertTrue(self.store())

        original = self.entry.read_bytes()

        with patch.object(
            cache_storage.os,
            "replace",
            side_effect=OSError("publication failed"),
        ):
            self.assertFalse(
                self.store(
                    log=SUCCESS_LOG.replace("95.0%", "99.0%")
                )
            )

        self.assertEqual(self.entry.read_bytes(), original)
        self.assertIsNotNone(self.load())
        self.assertEqual(
            list(self.entry.parent.glob(".pending-*")),
            [],
        )

    def test_linked_cache_record(self):
        self.assertTrue(self.store())

        linked = self.entry.parent / "linked.json"
        os.link(self.entry, linked)

        self.assertIsNone(self.load())
        self.assertFalse(self.store())

    def test_oversized_log(self):
        with patch.object(cache_storage, "MAX_LOG_BYTES", 32):
            self.assertFalse(self.store())

        self.assertFalse(self.entry.exists())

    def test_oversized_cache_record(self):
        self.assertTrue(self.store())

        with patch.object(cache_storage, "MAX_ENTRY_BYTES", 32):
            self.assertIsNone(self.load())

    def test_unknown_coverage_record(self):
        self.mutate(
            lambda record: record["coverage"].update({
                "unknown": "a" * 64,
            })
        )

        self.assertIsNone(self.load())


if __name__ == "__main__":
    unittest.main()
