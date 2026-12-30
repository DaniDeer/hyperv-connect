"""Independent qualification runner module ownership contracts."""

import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
MODULE = ROOT / "tools/qualification"

COMPONENTS = (
    "contract",
    "repository",
    "test_runner",
    "phases",
    "finalize",
    "commit",
    "push",
)

ENTRYPOINTS = (
    "phases",
    "finalize",
    "commit",
    "push",
)

REGRESSIONS = tuple(
    name
    for component in COMPONENTS
    for name in (component, component + "_boundary")
) + ("skill",)


class QualificationModuleLayoutTests(unittest.TestCase):

    def run_python(self, root, *arguments):
        environment = dict(os.environ)
        environment.pop("PYTHONPATH", None)

        return subprocess.run(
            [sys.executable, "-B", *arguments],
            cwd=root,
            env=environment,
            capture_output=True,
            text=True,
            check=False,
            timeout=30,
        )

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
                        / f"{component}.py"
                    ).exists()
                )

    def test_regression_ownership(self):
        for name in REGRESSIONS:
            with self.subTest(regression=name):
                self.assertTrue(
                    (MODULE / "tests" / f"test_{name}.py").is_file()
                )

                original = (
                    "qualification-"
                    + name.replace("_", "-")
                    + "-test.py"
                )

                self.assertFalse(
                    (ROOT / "tests/infrastructure" / original).exists()
                )

    def test_package_imports(self):
        imports = "; ".join(
            f"import tools.qualification.{component}"
            for component in COMPONENTS
        )

        result = self.run_python(ROOT, "-c", imports)

        self.assertEqual(
            result.returncode,
            0,
            result.stderr,
        )

    def test_module_entrypoints(self):
        for entrypoint in ENTRYPOINTS:
            with self.subTest(entrypoint=entrypoint):
                result = self.run_python(
                    ROOT,
                    "-m",
                    f"tools.qualification.{entrypoint}",
                    "--help",
                )

                self.assertEqual(
                    result.returncode,
                    0,
                    result.stderr,
                )

                self.assertIn("usage:", result.stdout)

    def test_import_without_cache_module(self):
        self.assertTrue((MODULE / "__init__.py").is_file())

        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            tools = root / "tools"

            tools.mkdir()

            shutil.copyfile(
                ROOT / "tools/__init__.py",
                tools / "__init__.py",
            )

            for package in (
                "qualification",
                "development_support",
            ):
                shutil.copytree(
                    ROOT / "tools" / package,
                    tools / package,
                    ignore=shutil.ignore_patterns(
                        "tests",
                        "__pycache__",
                    ),
                )

            self.assertFalse(
                (tools / "qualification_cache").exists()
            )

            for entrypoint in ENTRYPOINTS:
                with self.subTest(entrypoint=entrypoint):
                    result = self.run_python(
                        root,
                        "-m",
                        f"tools.qualification.{entrypoint}",
                        "--help",
                    )

                    self.assertEqual(
                        result.returncode,
                        0,
                        result.stderr,
                    )


if __name__ == "__main__":
    unittest.main()
