"""Independent generic cached gate orchestration regressions."""

import hashlib
import io
import tempfile
import unittest

from pathlib import Path
from unittest.mock import patch

from tools.development_support.evidence import (
    GENERIC_CACHE_PREFIX,
    MAX_GENERIC_LOG_BYTES,
    decode_generic_gate_receipt,
)

from tools.qualification_cache import generic_gate
from tools.qualification_cache.gate_execution import (
    GateExecutionResult,
)


GATE = "infrastructure-shell"
SCRIPT = "tools/quality_gates/infrastructure/shell/verify.sh"
KEY = "a" * 64
LOG = "Independent successful check\n"


class GenericGateTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.stream = io.StringIO()
        self.output = io.BytesIO()

        patcher = patch.object(
            generic_gate,
            "run_gate",
            side_effect=self.executed,
        )

        self.addCleanup(patcher.stop)
        self.run = patcher.start()

    def executed(
        self,
        root,
        gate,
        script,
        log_path,
        *,
        fresh=False,
        output=None,
    ):
        self.assertEqual(root, self.root)
        self.assertEqual(gate, GATE)
        self.assertEqual(script, SCRIPT)

        log_path.write_text(LOG)

        if output is not None:
            output.write(LOG.encode())

        return GateExecutionResult(
            0, "executed", KEY, True
        )

    def cached(self, log_path, log=LOG):
        log_path.write_text(log)

        return GateExecutionResult(
            0, "cached", KEY, False
        )

    def execute(self):
        return generic_gate.execute_gate(
            self.root,
            GATE,
            SCRIPT,
            self.stream,
            self.output,
        )

    def test_executed_gate_emits_pass(self):
        self.assertEqual(self.execute(), 0)

        self.assertIn(
            "PASS: verify-infrastructure-shell.sh (",
            self.stream.getvalue(),
        )

        self.assertEqual(self.output.getvalue(), LOG.encode())
        self.run.assert_called_once()

    def test_successful_storage_is_reported(self):
        self.assertEqual(self.execute(), 0)

        self.assertIn(
            "CACHE STORED: verify-infrastructure-shell.sh",
            self.stream.getvalue(),
        )

    def test_cache_bypass_is_reported(self):
        def bypass(*args, **kwargs):
            self.executed(*args, **kwargs)

            return GateExecutionResult(
                0, "executed", None, False
            )

        self.run.side_effect = bypass

        self.assertEqual(self.execute(), 0)

        self.assertIn(
            "CACHE BYPASS: verify-infrastructure-shell.sh",
            self.stream.getvalue(),
        )

    def test_cached_gate_emits_valid_evidence(self):
        self.run.side_effect = (
            lambda root, gate, script, log_path, **kwargs:
            self.cached(log_path)
        )

        self.assertEqual(self.execute(), 0)

        lines = self.stream.getvalue().splitlines()

        index = next(
            index
            for index, line in enumerate(lines)
            if line.startswith(GENERIC_CACHE_PREFIX)
        )

        self.assertEqual(
            decode_generic_gate_receipt(
                lines[index], lines[index + 1]
            ),
            GATE,
        )

        digest = hashlib.sha256(LOG.encode()).hexdigest()

        self.assertIn(f"input={KEY}", lines[index + 1])
        self.assertIn(f"log={digest}", lines[index + 1])

        self.assertNotIn(
            "PASS: verify-infrastructure-shell.sh",
            self.stream.getvalue(),
        )

        self.assertEqual(self.output.getvalue(), b"")
        self.run.assert_called_once()

    def test_oversized_cached_log_executes_fresh(self):
        def oversized(
            root, gate, script, log_path, **kwargs
        ):
            if kwargs.get("fresh"):
                return self.executed(
                    root, gate, script, log_path, **kwargs
                )

            return self.cached(
                log_path,
                "x" * (MAX_GENERIC_LOG_BYTES + 1),
            )

        self.run.side_effect = oversized

        self.assertEqual(self.execute(), 0)
        self.assertEqual(self.run.call_count, 2)
        self.assertTrue(self.run.call_args.kwargs["fresh"])

        self.assertNotIn(
            GENERIC_CACHE_PREFIX,
            self.stream.getvalue(),
        )

        self.assertIn(
            "PASS: verify-infrastructure-shell.sh",
            self.stream.getvalue(),
        )

    def test_missing_cached_log_executes_fresh(self):
        def missing(*args, **kwargs):
            if kwargs.get("fresh"):
                return self.executed(*args, **kwargs)

            return GateExecutionResult(
                0, "cached", KEY, False
            )

        self.run.side_effect = missing

        self.assertEqual(self.execute(), 0)
        self.assertEqual(self.run.call_count, 2)
        self.assertTrue(self.run.call_args.kwargs["fresh"])

    def test_failure_preserves_exit_status(self):
        self.run.side_effect = None
        self.run.return_value = GateExecutionResult(
            17, "executed", KEY, False
        )

        self.assertEqual(self.execute(), 17)

        self.assertNotIn("PASS:", self.stream.getvalue())
        self.assertNotIn("CACHED:", self.stream.getvalue())

    def test_signal_preserves_failure(self):
        self.run.side_effect = None
        self.run.return_value = GateExecutionResult(
            -15, "executed", KEY, False
        )

        self.assertEqual(self.execute(), 143)
        self.assertNotIn("PASS:", self.stream.getvalue())

    def test_invalid_cached_result_rejected(self):
        self.run.side_effect = None
        self.run.return_value = GateExecutionResult(
            17, "cached", KEY, False
        )

        with self.assertRaises(ValueError):
            self.execute()

        self.assertNotIn("PASS:", self.stream.getvalue())


if __name__ == "__main__":
    unittest.main()
