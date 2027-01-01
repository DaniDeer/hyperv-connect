"""Independent canonical qualification diagnostics regressions."""

import contextlib
import io
import sys
import tempfile
import unittest

from pathlib import Path

from tools.qualification.finalize import _run_canonical


class CanonicalFailureDiagnosticsTests(unittest.TestCase):
    def execute(self, source):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            log = root / "canonical.log"
            output = io.StringIO()

            with contextlib.redirect_stdout(output):
                status = _run_canonical(
                    root,
                    [sys.executable, "-c", source],
                    log,
                )

            return status, output.getvalue(), log.read_text()

    def test_failed_gate_displays_actual_failure(self):
        status, output, log = self.execute(
            "print('=== Running verify-code.sh ===')\n"
            "print('Concrete linter failure')\n"
            "raise SystemExit(17)\n"
        )

        self.assertEqual(status, 17)
        self.assertIn(
            "=== Canonical qualification failure diagnostics ===",
            output,
        )
        self.assertIn("Concrete linter failure", output)
        self.assertIn("Concrete linter failure", log)

    def test_successful_gate_preserves_compact_output(self):
        status, output, log = self.execute(
            "print('=== Running verify-code.sh ===')\n"
            "print('Verbose successful diagnostic')\n"
            "print('PASS: verify-code.sh (1s)')\n"
        )

        self.assertEqual(status, 0)
        self.assertNotIn("failure diagnostics", output)
        self.assertNotIn("Verbose successful diagnostic", output)
        self.assertIn("Verbose successful diagnostic", log)
        self.assertIn("PASS: verify-code.sh", output)

    def test_failed_gate_diagnostics_are_bounded(self):
        status, output, log = self.execute(
            "print('=== Running verify-code.sh ===')\n"
            "for index in range(100):\n"
            "    print(f'diagnostic-line-{index:03d}')\n"
            "raise SystemExit(1)\n"
        )

        self.assertEqual(status, 1)
        self.assertIn("diagnostic-line-099", output)
        self.assertNotIn("diagnostic-line-000", output)
        self.assertIn("diagnostic-line-000", log)
        self.assertIn("diagnostic-line-099", log)

    def test_previous_gate_and_encoded_evidence_not_replayed(self):
        status, output, log = self.execute(
            "print('=== Running verify-infrastructure.sh ===')\n"
            "print('Previous successful gate detail')\n"
            "print('PASS: verify-infrastructure.sh (1s)')\n"
            "print('=== Running verify-code.sh ===')\n"
            "print('GATE-CACHE-EVIDENCE: ENCODED_PAYLOAD')\n"
            "print('Current gate failure')\n"
            "raise SystemExit(1)\n"
        )

        self.assertEqual(status, 1)

        self.assertIn("Current gate failure", output)

        self.assertNotIn(
            "Previous successful gate detail", output
        )
        self.assertNotIn("ENCODED_PAYLOAD", output)

        self.assertIn("Previous successful gate detail", log)
        self.assertIn("ENCODED_PAYLOAD", log)
        self.assertIn("Current gate failure", log)


if __name__ == "__main__":
    unittest.main()
