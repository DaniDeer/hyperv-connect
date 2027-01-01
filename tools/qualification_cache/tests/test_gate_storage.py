"""Independent generic quality gate cache storage regressions."""

import json
import os
import unittest

import test_inputs as fixtures

from tools.qualification_cache.config import load_profile

from tools.qualification_cache.gate_storage import (
    invalidate_gate_success,
    load_gate_success,
    store_gate_success,
)


GATE = "infrastructure-shell"
OTHER = "repository-automation"

KEY = "a" * 64
OTHER_KEY = "b" * 64

LOG = "=== Shell qualification ===\nAll checks passed.\n"


class GateStorageTests(unittest.TestCase):

    def setUp(self):
        fixture = fixtures.QualificationCacheInputsTests(
            "test_valid_fingerprint",
        )

        self.addCleanup(fixture.doCleanups)
        fixture.setUp()

        self.root = fixture.root

        self.cache = (
            self.root
            / ".git"
            / load_profile(self.root).cache_directory
            / "gates"
        )

    def entry(self, gate=GATE, key=KEY):
        return self.cache / gate / f"{key}.json"

    def store(self, gate=GATE, key=KEY, log=LOG, exit_code=0):
        return store_gate_success(
            self.root,
            gate,
            key,
            log,
            exit_code,
        )

    def load(self, gate=GATE, key=KEY):
        return load_gate_success(
            self.root,
            gate,
            key,
        )

    def require_success(self):
        self.assertTrue(self.store())

        result = self.load()

        self.assertIsNotNone(result)

        return result

    def test_valid_roundtrip(self):
        result = self.require_success()

        self.assertEqual(result.gate, GATE)
        self.assertEqual(result.key, KEY)
        self.assertEqual(result.log, LOG)

    def test_independent_gate_namespaces(self):
        self.require_success()

        self.assertTrue(
            self.store(gate=OTHER, log="Other gate passed\n"),
        )

        self.assertEqual(self.load().log, LOG)
        self.assertEqual(
            self.load(gate=OTHER).log,
            "Other gate passed\n",
        )

    def test_independent_keys(self):
        self.require_success()

        self.assertTrue(
            self.store(
                key=OTHER_KEY,
                log="Different inputs passed\n",
            ),
        )

        self.assertEqual(self.load().log, LOG)
        self.assertEqual(
            self.load(key=OTHER_KEY).log,
            "Different inputs passed\n",
        )

    def test_refresh_successful_result(self):
        self.require_success()

        self.assertTrue(
            self.store(log="Refreshed result\n"),
        )

        self.assertEqual(
            self.load().log,
            "Refreshed result\n",
        )

    def test_failed_storage_preserves_success(self):
        self.require_success()

        self.assertFalse(
            self.store(log="Failed\n", exit_code=7),
        )

        self.assertEqual(self.load().log, LOG)

    def test_tampered_log_rejected(self):
        self.require_success()

        path = self.entry()
        record = json.loads(path.read_text())
        record["log"] = "Tampered evidence\n"

        path.write_text(json.dumps(record))

        self.assertIsNone(self.load())

    def test_wrong_gate_identity_rejected(self):
        self.require_success()

        path = self.entry()
        record = json.loads(path.read_text())
        record["gate"] = OTHER

        path.write_text(json.dumps(record))

        self.assertIsNone(self.load())

    def test_wrong_key_rejected(self):
        self.require_success()

        path = self.entry()
        record = json.loads(path.read_text())
        record["key"] = OTHER_KEY

        path.write_text(json.dumps(record))

        self.assertIsNone(self.load())

    def test_invalidate_success(self):
        self.require_success()

        self.assertTrue(
            invalidate_gate_success(
                self.root,
                GATE,
                KEY,
            ),
        )

        self.assertIsNone(self.load())

    def test_missing_result(self):
        self.assertIsNone(self.load())

    def test_failed_execution_not_recorded(self):
        for status in (1, 7, -2, 130, True):
            with self.subTest(status=status):
                self.assertFalse(
                    self.store(exit_code=status),
                )

        self.assertIsNone(self.load())

    def test_invalid_key_or_gate_rejected(self):
        candidates = (
            ("../outside", KEY),
            ("", KEY),
            ("invalid/gate", KEY),
            (GATE, "../outside"),
            (GATE, "invalid"),
        )

        for gate, key in candidates:
            with self.subTest(gate=gate, key=key):
                self.assertFalse(
                    self.store(gate=gate, key=key),
                )
                self.assertIsNone(
                    self.load(gate=gate, key=key),
                )

    def test_empty_or_invalid_log_rejected(self):
        for log in ("", " \n", None, "\x00"):
            with self.subTest(log=log):
                self.assertFalse(
                    self.store(log=log),
                )

        self.assertIsNone(self.load())

    def test_symlink_cache_directory_rejected(self):
        target = self.root / "external-cache"
        target.mkdir()

        self.cache.parent.mkdir(parents=True)
        self.cache.symlink_to(target, target_is_directory=True)

        self.assertFalse(self.store())
        self.assertIsNone(self.load())
        self.assertEqual(list(target.iterdir()), [])

    def test_symlink_entry_rejected(self):
        target = self.root / "external.json"
        target.write_text("unchanged")

        path = self.entry()
        path.parent.mkdir(parents=True)
        path.symlink_to(target)

        self.assertFalse(self.store())
        self.assertIsNone(self.load())
        self.assertEqual(target.read_text(), "unchanged")

    def test_hardlink_entry_rejected(self):
        target = self.root / "external.json"
        target.write_text("unchanged")

        path = self.entry()
        path.parent.mkdir(parents=True)
        os.link(target, path)

        self.assertFalse(self.store())
        self.assertIsNone(self.load())
        self.assertEqual(target.read_text(), "unchanged")


if __name__ == "__main__":
    unittest.main()
