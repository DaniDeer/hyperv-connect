"""Independent qualification cache module ownership contracts."""

import os
import subprocess
import sys
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
MODULE = ROOT / "tools/qualification_cache"

COMPONENTS = (
    "inputs",
    "runtime",
    "storage",
    "execution",
    "gate",
)

REGRESSIONS = (
    "inputs",
    "inputs_boundary",
    "inputs_artifact",
    "runtime",
    "runtime_boundary",
    "storage",
    "storage_boundary",
    "execution",
    "execution_boundary",
    "integration",
    "integration_boundary",
    "replay",
)


class CacheModuleLayoutTests(unittest.TestCase):

    def test_module_ownership(self):
        self.assertTrue((MODULE / "__init__.py").is_file())

        for component in COMPONENTS:
            with self.subTest(component=component):
                self.assertTrue(
                    (MODULE / f"{component}.py").is_file()
                )
                self.assertFalse(
                    (
                        ROOT
                        / "scripts/qualification"
                        / f"cache_{component}.py"
                    ).exists()
                )

    def test_regression_ownership(self):
        for regression in REGRESSIONS:
            with self.subTest(regression=regression):
                self.assertTrue(
                    (
                        MODULE / "tests" / f"test_{regression}.py"
                    ).is_file()
                )

                original = (
                    "qualification-cache-"
                    + regression.replace("_", "-")
                    + "-test.py"
                )

                self.assertFalse(
                    (
                        ROOT / "tests/infrastructure" / original
                    ).exists()
                )

    def test_module_imports(self):
        environment = dict(os.environ)
        environment.pop("PYTHONPATH", None)

        imports = "; ".join(
            f"import tools.qualification_cache.{component}"
            for component in COMPONENTS
        )

        result = subprocess.run(
            [sys.executable, "-B", "-c", imports],
            cwd=ROOT,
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


if __name__ == "__main__":
    unittest.main()
