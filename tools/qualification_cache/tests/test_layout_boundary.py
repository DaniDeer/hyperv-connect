"""Qualification cache isolation and dependency boundaries."""

import os
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


class CacheModuleBoundaryTests(unittest.TestCase):

    def test_import_without_qualification_orchestration(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)

            destination = root / "tools"
            destination.mkdir()

            shutil.copyfile(
                ROOT / "tools/__init__.py",
                destination / "__init__.py",
            )

            for package in (
                "qualification_cache",
                "development_support",
            ):
                shutil.copytree(
                    ROOT / "tools" / package,
                    destination / package,
                    ignore=shutil.ignore_patterns(
                        "tests",
                        "__pycache__",
                    ),
                )

            self.assertFalse((root / "scripts").exists())

            environment = dict(os.environ)
            environment.pop("PYTHONPATH", None)

            result = subprocess.run(
                [
                    sys.executable,
                    "-B",
                    "-m",
                    "tools.qualification_cache.gate",
                    "--help",
                ],
                cwd=root,
                env=environment,
                capture_output=True,
                text=True,
                check=False,
                timeout=30,
            )

            self.assertEqual(
                result.returncode,
                0,
                result.stderr,
            )

            self.assertIn("require-hit", result.stdout)

    def test_shared_dependency_changes_invalidate_cache(self):
        namespace = runpy.run_path(
            str(Path(__file__).with_name("test_inputs.py"))
        )

        fixture = namespace["QualificationCacheInputsTests"](
            "test_valid_fingerprint"
        )

        self.addCleanup(fixture.doCleanups)
        fixture.setUp()

        path = "tools/development_support/repository.py"

        original = fixture.key()

        fixture.write(path, "# Shared dependency\n")
        added = fixture.key()

        self.assertNotEqual(original, added)

        fixture.write(path, "# Changed shared dependency\n")

        self.assertNotEqual(added, fixture.key())


if __name__ == "__main__":
    unittest.main()
