"""Local and fresh race qualification separation."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from tools.qualification_cache.gate import _execute_live


MODULE = "tools.qualification_cache.gate"
LOCAL = "tools/qualification_cache/verify-tests.sh"


class RaceIntegrationTests(unittest.TestCase):

    @patch(f"{MODULE}._execute_canonical")
    @patch(f"{MODULE}._execute_script", return_value=0)
    def test_explicit_local_composition(self, execute, fresh):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / LOCAL

            path.parent.mkdir(parents=True)
            path.write_text("#!/usr/bin/env bash\n")

            self.assertEqual(
                _execute_live(root, root / "log"),
                0,
            )

            execute.assert_called_once()
            self.assertEqual(execute.call_args.args[1], LOCAL)
            fresh.assert_not_called()

    @patch(f"{MODULE}._execute_canonical", return_value=0)
    @patch(f"{MODULE}._execute_script")
    def test_legacy_fresh_fallback(self, execute, fresh):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)

            self.assertEqual(
                _execute_live(root, root / "log"),
                0,
            )

            fresh.assert_called_once()
            execute.assert_not_called()
