"""Progress lifecycle and evidence isolation boundaries."""

import contextlib
import io
import sys
import tempfile
import unittest
from pathlib import Path

from tools.development_support.progress import ConsoleProgress


ROOT = Path(__file__).resolve().parents[3]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from finalize import _run_canonical


class InteractiveStream(io.StringIO):

    def isatty(self):
        return True


class ConsoleProgressBoundaryTests(unittest.TestCase):

    def test_invalid_multiline_task(self):
        with self.assertRaises(ValueError):
            ConsoleProgress(
                io.StringIO(),
                "invalid\nlabel",
            )

    def test_nonterminal_close_is_silent(self):
        stream = io.StringIO()

        progress = ConsoleProgress(
            stream,
            "test",
            clock=lambda: 0,
        )

        progress.close()
        progress.tick()

        self.assertEqual(stream.getvalue(), "")

    def test_successful_execution_preserves_raw_evidence(self):
        self.verify_execution(0)

    def test_failed_execution_preserves_raw_evidence(self):
        self.verify_execution(7)

    def verify_execution(self, exit_code):
        transcript = (
            "=== Running verify-tests.sh ===\n"
            "actual child process output\n"
        )

        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "canonical.log"
            stream = InteractiveStream()

            command = [
                sys.executable,
                "-B",
                "-c",
                "import sys; "
                f"sys.stdout.write({transcript!r}); "
                f"sys.exit({exit_code})",
            ]

            with contextlib.redirect_stdout(stream):
                observed = _run_canonical(
                    ROOT,
                    command,
                    log,
                )

            self.assertEqual(observed, exit_code)

            self.assertEqual(
                log.read_bytes(),
                transcript.encode("utf-8"),
            )

            self.assertNotIn(b"\r", log.read_bytes())
            self.assertNotIn(b"\x1b", log.read_bytes())

            self.assertIn(
                "=== Running verify-tests.sh ===\n",
                stream.getvalue(),
            )


if __name__ == "__main__":
    unittest.main()
