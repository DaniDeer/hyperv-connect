"""Independent quality gate execution plan regressions."""

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from tools.quality_gates.contract import GateManifestError
from tools.quality_gates.manifest import load_manifest
from tools.quality_gates.plan import load_plan


ROOT = Path(__file__).resolve().parents[3]

MANIFEST = """schema_version = 1

[[gates]]
id = "infrastructure"
package = "infrastructure"
script = "scripts/verify-infrastructure.sh"
cache = "never"

[[gates]]
id = "tests"
package = "product"
script = "scripts/verify-tests.sh"
cache = "local"
"""

INFRA = "scripts/verify-infrastructure.sh"
TESTS = "scripts/verify-tests.sh"


class QualityGatePlanTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)

        (self.root / "quality-gates.toml").write_text(
            MANIFEST,
        )

        self.create_script(INFRA)
        self.create_script(TESTS)

    def create_script(self, name):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)

        path.write_text(
            "#!/usr/bin/env bash\nexit 99\n",
        )

        path.chmod(0o755)
        return path

    def valid_plan(self, root=None):
        try:
            return load_plan(
                self.root if root is None else root,
            )
        except GateManifestError as error:
            self.fail(f"Valid execution plan rejected: {error}")

    def execute_cli(self):
        return subprocess.run(
            [
                sys.executable,
                "-B",
                "-m",
                "tools.quality_gates.plan",
                str(self.root),
            ],
            cwd=ROOT,
            capture_output=True,
            text=True,
            timeout=5,
        )

    def test_valid_plan(self):
        self.assertEqual(
            self.valid_plan(),
            load_manifest(self.root),
        )

    def test_declared_plan_order(self):
        plan = self.valid_plan()

        self.assertEqual(
            tuple(gate.id for gate in plan.gates),
            ("infrastructure", "tests"),
        )

    def test_preflight_does_not_execute_scripts(self):
        marker = self.root / "executed"

        (self.root / INFRA).write_text(
            "#!/usr/bin/env bash\n"
            f'touch "{marker}"\n',
        )

        self.valid_plan()

        self.assertFalse(marker.exists())

    def test_repository_plan(self):
        self.assertEqual(
            self.valid_plan(ROOT),
            load_manifest(ROOT),
        )

    def test_cli_valid_plan(self):
        result = self.execute_cli()

        self.assertEqual(
            result.returncode,
            0,
            result.stderr,
        )

        self.assertEqual(
            result.stdout.splitlines(),
            [
                "infrastructure\tinfrastructure"
                "\tscripts/verify-infrastructure.sh\tnever",
                "tests\tproduct"
                "\tscripts/verify-tests.sh\tlocal",
            ],
        )

        self.assertEqual(result.stderr, "")

    def test_missing_script_rejected(self):
        (self.root / TESTS).unlink()

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_nonexecutable_script_rejected(self):
        (self.root / TESTS).chmod(0o644)

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_script_directory_rejected(self):
        path = self.root / TESTS

        path.unlink()
        path.mkdir()

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_script_symlink_rejected(self):
        path = self.root / TESTS
        path.unlink()

        target = self.create_script("other.sh")
        path.symlink_to(target)

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_dangling_script_symlink_rejected(self):
        path = self.root / TESTS
        path.unlink()

        path.symlink_to(self.root / "missing.sh")

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_script_hardlink_rejected(self):
        path = self.root / TESTS

        os.link(path, self.root / "other.sh")

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_symlink_parent_rejected(self):
        scripts = self.root / "scripts"
        target = self.root / "redirected"

        scripts.rename(target)
        scripts.symlink_to(target, target_is_directory=True)

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_missing_manifest_rejected(self):
        (self.root / "quality-gates.toml").unlink()

        with self.assertRaises(GateManifestError):
            load_plan(self.root)

    def test_cli_invalid_plan_has_no_partial_output(self):
        (self.root / TESTS).unlink()

        result = self.execute_cli()

        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")
        self.assertIn("ERROR:", result.stderr)


if __name__ == "__main__":
    unittest.main()
