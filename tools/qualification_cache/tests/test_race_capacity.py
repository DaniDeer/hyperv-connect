"""Race evidence capacity and execution identity regressions."""

import unittest

from test_race_evidence import PACKAGE, event, valid_log

from tools.development_support.race_evidence import (
    validate_race_package_log,
)
from tools.qualification_cache.race_identity import RACE_ARGUMENTS


class RaceCapacityTests(unittest.TestCase):

    def test_large_valid_package_evidence(self):
        log = valid_log().replace(
            event("start"),
            event("start")
            + event("output", Output="a" * (3 * 1024 * 1024)),
        )

        self.assertTrue(validate_race_package_log(PACKAGE, log))

    def test_oversized_package_evidence(self):
        log = valid_log().replace(
            event("start"),
            event("start")
            + event("output", Output="a" * (8 * 1024 * 1024)),
        )

        self.assertFalse(validate_race_package_log(PACKAGE, log))

    def test_native_verbose_execution_identity(self):
        self.assertIn("-v", RACE_ARGUMENTS)
        self.assertNotIn("-json", RACE_ARGUMENTS)

    def test_large_incomplete_evidence_rejected(self):
        log = (
            event("start")
            + event("output", Output="a" * (3 * 1024 * 1024))
        )

        self.assertFalse(validate_race_package_log(PACKAGE, log))
