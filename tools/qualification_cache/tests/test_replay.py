"""Independent cache-only replay and shell identity regressions."""

import contextlib
import io
import runpy
import sys
import unittest
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[3]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from tools.qualification_cache import gate as cache_gate


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_storage.py"
        )
    )
)

KEY = NAMESPACE["KEY"]
SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]


class QualificationCacheReplayTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheStorageTests"
        ]

        self.fixture = fixture_class("test_valid_roundtrip")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.calls = []

    def execute(self, root, log_path):
        self.calls.append(root)
        log_path.write_text(SUCCESS_LOG)
        return 0

    def invoke(self, *arguments):
        output = io.StringIO()

        with (
            contextlib.chdir(self.root),
            contextlib.redirect_stdout(output),
            contextlib.redirect_stderr(output),
            patch.object(
                sys, "argv",
                ["cache_gate.py", *arguments],
            ),
            patch.object(
                cache_gate,
                "runtime_fingerprint",
                return_value=KEY,
            ),
            patch.object(
                cache_gate,
                "_execute_live",
                side_effect=self.execute,
            ),
        ):
            status = cache_gate.main()

        return status, output.getvalue()

    def test_require_hit_missing(self):
        status, _ = self.invoke("require-hit")

        self.assertEqual(status, 1)
        self.assertEqual(self.calls, [])
        self.assertIsNone(self.fixture.load())

    def test_require_hit_available(self):
        self.assertTrue(self.fixture.store())

        status, output = self.invoke("require-hit")

        self.assertEqual(status, 0)
        self.assertEqual(self.calls, [])
        self.assertIn("CACHED: verify-tests.sh", output)

    def test_unknown_argument_rejected(self):
        with self.assertRaises(SystemExit) as result:
            self.invoke("unknown")

        self.assertEqual(result.exception.code, 2)
        self.assertEqual(self.calls, [])

    def test_shell_directory_bookkeeping(self):
        fixture = self.fixture.fixture

        original = fixture.key()

        fixture.environment["PWD"] = str(self.root)
        fixture.environment["OLDPWD"] = "/previous/directory"

        self.assertEqual(original, fixture.key())


if __name__ == "__main__":
    unittest.main()
