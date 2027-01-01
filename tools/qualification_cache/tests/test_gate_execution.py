"""Independent generic quality gate execution regressions."""

import io
import subprocess
import tempfile
import unittest

from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from tools.qualification_cache import gate_execution as execution


GATE = "infrastructure-shell"
SCRIPT = "tools/quality_gates/infrastructure/shell/verify.sh"
KEY = "a" * 64
OTHER_KEY = "b" * 64
LOG = "Independent successful gate output\n"


class GateExecutionTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        base = Path(temporary.name)
        self.root = base / "repository"
        self.root.mkdir()

        subprocess.run(
            ["git", "init", "-q", str(self.root)],
            check=True,
        )

        script = self.root / SCRIPT
        script.parent.mkdir(parents=True)
        script.write_text(
            "#!/bin/bash\nprintf 'Hello gate\\n'\n",
            encoding="utf-8",
        )
        script.chmod(0o755)

        self.log = base / "gate.log"
        self.cached = SimpleNamespace(log=LOG)

        self.acquire = self.mock(
            "acquire_gate_key", return_value=KEY
        )
        self.load = self.mock(
            "load_gate_success", return_value=None
        )
        self.store = self.mock(
            "store_gate_success", return_value=True
        )
        self.invalidate = self.mock(
            "invalidate_gate_success", return_value=True
        )
        self.execute = self.mock(
            "_execute_gate",
            side_effect=self.successful_execution,
        )

    def mock(self, name, **kwargs):
        patcher = patch.object(execution, name, **kwargs)
        self.addCleanup(patcher.stop)
        return patcher.start()

    def successful_execution(
        self, root, script, log_path, output=None
    ):
        self.assertEqual(root, self.root)
        self.assertEqual(script, SCRIPT)

        with log_path.open("x", encoding="utf-8") as stream:
            stream.write(LOG)

        return 0

    def run_gate(self, **kwargs):
        return execution.run_gate(
            self.root,
            GATE,
            SCRIPT,
            self.log,
            **kwargs,
        )

    def test_cache_miss_executes_and_stores(self):
        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "executed")
        self.assertEqual(result.key, KEY)
        self.assertTrue(result.cache_saved)

        self.execute.assert_called_once()
        self.store.assert_called_once_with(
            self.root, GATE, KEY, LOG, 0
        )

    def test_cache_hit_skips_execution(self):
        self.load.return_value = self.cached

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "cached")
        self.assertEqual(result.key, KEY)
        self.assertFalse(result.cache_saved)
        self.assertEqual(self.log.read_text(), LOG)

        self.execute.assert_not_called()
        self.store.assert_not_called()

    def test_fresh_execution_bypasses_lookup(self):
        self.load.return_value = self.cached

        result = self.run_gate(fresh=True)

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.exit_code, 0)
        self.load.assert_not_called()
        self.execute.assert_called_once()
        self.store.assert_called_once()

    def test_unqualified_inputs_execute_fresh(self):
        self.acquire.return_value = None

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertEqual(result.status, "executed")
        self.assertIsNone(result.key)
        self.assertFalse(result.cache_saved)

        self.execute.assert_called_once()
        self.load.assert_not_called()
        self.store.assert_not_called()

    def test_changed_inputs_during_lookup(self):
        self.load.return_value = self.cached
        self.acquire.side_effect = [
            KEY, OTHER_KEY, OTHER_KEY
        ]

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.assertEqual(result.key, OTHER_KEY)
        self.execute.assert_called_once()

        self.store.assert_called_once_with(
            self.root, GATE, OTHER_KEY, LOG, 0
        )

    def test_changed_cache_record_during_lookup(self):
        self.load.side_effect = [
            self.cached,
            SimpleNamespace(log="Changed\n"),
        ]

        result = self.run_gate()

        self.assertEqual(result.status, "executed")
        self.execute.assert_called_once()

    def test_changed_inputs_during_execution(self):
        self.acquire.side_effect = [KEY, OTHER_KEY]

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)
        self.store.assert_not_called()

    def test_failed_execution_invalidates_success(self):
        self.execute.side_effect = None
        self.execute.return_value = 17

        result = self.run_gate(fresh=True)

        self.assertEqual(result.exit_code, 17)
        self.assertFalse(result.cache_saved)

        self.invalidate.assert_called_once_with(
            self.root, GATE, KEY
        )
        self.store.assert_not_called()

    def test_interrupted_execution_invalidates_success(self):
        self.execute.side_effect = KeyboardInterrupt

        with self.assertRaises(KeyboardInterrupt):
            self.run_gate()

        self.invalidate.assert_called_once_with(
            self.root, GATE, KEY
        )
        self.store.assert_not_called()

    def test_missing_execution_log_is_not_cached(self):
        self.execute.side_effect = None
        self.execute.return_value = 0

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)
        self.store.assert_not_called()

    def test_storage_failure_preserves_success(self):
        self.store.return_value = False

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)

    def test_storage_exception_preserves_success(self):
        self.store.side_effect = OSError("Unavailable")

        result = self.run_gate()

        self.assertEqual(result.exit_code, 0)
        self.assertFalse(result.cache_saved)

    def test_existing_execution_log_is_preserved(self):
        self.log.write_text("Protected\n")

        with self.assertRaises(ValueError):
            self.run_gate()

        self.assertEqual(
            self.log.read_text(), "Protected\n"
        )
        self.execute.assert_not_called()

    def test_invalid_exit_status_rejected(self):
        self.execute.side_effect = None
        self.execute.return_value = True

        with self.assertRaises(ValueError):
            self.run_gate()

        self.store.assert_not_called()
        self.invalidate.assert_called_once_with(
            self.root, GATE, KEY
        )

    def test_script_symlink_rejected(self):
        script = self.root / SCRIPT
        script.unlink()
        script.symlink_to("/bin/true")

        with self.assertRaises(ValueError):
            self.run_gate()

        self.execute.assert_not_called()


class GateKeyTests(unittest.TestCase):
    def setUp(self):
        self.root = Path("/example/repository")

        self.scope = SimpleNamespace(
            gate_id=GATE,
            script=SCRIPT,
        )

        self.declaration = SimpleNamespace(
            gate_id=GATE,
            scope_for=lambda script, identity: self.scope,
            runtime_tools=("bash", "git", "python3"),
        )

        self.profile = SimpleNamespace(
            gates=(self.declaration,),
            identity="d" * 64,
        )

        self.manifest = self.mock(
            "load_manifest",
            return_value=SimpleNamespace(
                gates=(
                    SimpleNamespace(
                        id=GATE,
                        script=SCRIPT,
                        cache="local",
                    ),
                ),
            ),
        )

        self.config = self.mock(
            "load_profile",
            return_value=self.profile,
        )
        self.inventory = self.mock(
            "gate_source_inventory",
            return_value={"example": "inventory"},
        )
        self.runtime = self.mock(
            "gate_runtime_identity",
            return_value="c" * 64,
        )
        self.fingerprint = self.mock(
            "fingerprint_gate",
            return_value=KEY,
        )

    def mock(self, name, **kwargs):
        patcher = patch.object(execution, name, **kwargs)
        self.addCleanup(patcher.stop)
        return patcher.start()

    def test_declared_gate_identity(self):
        self.assertEqual(
            execution.acquire_gate_key(
                self.root, GATE, SCRIPT
            ),
            KEY,
        )

        self.config.assert_called_once_with(self.root)
        self.inventory.assert_called_once_with(self.root)

        self.runtime.assert_called_once_with(
            self.root, self.declaration.runtime_tools
        )
        self.fingerprint.assert_called_once_with(
            self.scope,
            self.inventory.return_value,
            self.runtime.return_value,
        )

    def test_undeclared_gate_rejected(self):
        self.assertIsNone(
            execution.acquire_gate_key(
                self.root, "unknown", SCRIPT
            )
        )
        self.fingerprint.assert_not_called()

    def test_different_script_rejected(self):
        self.assertIsNone(
            execution.acquire_gate_key(
                self.root, GATE, "scripts/other.sh"
            )
        )
        self.fingerprint.assert_not_called()

    def test_invalid_profile_bypasses_cache(self):
        self.config.side_effect = ValueError("Invalid")

        self.assertIsNone(
            execution.acquire_gate_key(
                self.root, GATE, SCRIPT
            )
        )
        self.fingerprint.assert_not_called()

    def test_unqualified_runtime_bypasses_cache(self):
        self.runtime.return_value = None

        self.assertIsNone(
            execution.acquire_gate_key(
                self.root, GATE, SCRIPT
            )
        )
        self.fingerprint.assert_not_called()

    def test_unqualified_inventory_bypasses_cache(self):
        self.inventory.return_value = None

        self.assertIsNone(
            execution.acquire_gate_key(
                self.root, GATE, SCRIPT
            )
        )
        self.fingerprint.assert_not_called()


class GateProcessTests(unittest.TestCase):
    def test_real_gate_execution_and_output(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            script = root / "verify.sh"
            log = root / "execution.log"
            output = io.BytesIO()

            script.write_text(
                "#!/bin/bash\n"
                "printf 'stdout\\n'\n"
                "printf 'stderr\\n' >&2\n"
                "exit 7\n"
            )
            script.chmod(0o755)

            status = execution._execute_gate(
                root, "verify.sh", log, output
            )

            self.assertEqual(status, 7)
            self.assertEqual(
                log.read_bytes(), b"stdout\nstderr\n"
            )
            self.assertEqual(
                output.getvalue(), log.read_bytes()
            )


if __name__ == "__main__":
    unittest.main()
