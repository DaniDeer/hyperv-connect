"""Architectural dependency boundaries for the qualification runner."""

import ast
import sys
import unittest
from pathlib import Path


MODULE = Path(__file__).resolve().parents[1]

COMPONENTS = {
    "config",
    "profile_binding",
    "contract",
    "repository",
    "test_runner",
    "phases",
    "finalize",
    "commit",
    "push",
}


class QualificationModuleBoundaryTests(unittest.TestCase):

    def implementation(self):
        for path in sorted(MODULE.glob("*.py")):
            yield path, ast.parse(path.read_text())

    def assert_external_import(self, name):
        self.assertTrue(
            name.split(".", 1)[0] in sys.stdlib_module_names
            or name == "tools.development_support"
            or name.startswith("tools.development_support.")
            or name in {
                "tools.quality_gates.contract",
                "tools.quality_gates.manifest",
            },
            f"Unauthorized module dependency: {name}",
        )

    def test_allowed_import_dependencies(self):
        for path, tree in self.implementation():
            for node in ast.walk(tree):
                with self.subTest(
                    component=path.name,
                    line=getattr(node, "lineno", None),
                ):
                    if isinstance(node, ast.Import):
                        for alias in node.names:
                            self.assert_external_import(alias.name)

                    elif isinstance(node, ast.ImportFrom):
                        if node.level:
                            self.assertEqual(node.level, 1)
                            self.assertIn(node.module, COMPONENTS)
                        else:
                            self.assert_external_import(
                                node.module or ""
                            )

    def test_no_script_import_path_bootstrap(self):
        for path, tree in self.implementation():
            with self.subTest(component=path.name):
                for node in ast.walk(tree):
                    if isinstance(node, ast.Attribute):
                        self.assertNotEqual(
                            ast.unparse(node),
                            "sys.path",
                        )

    def test_no_legacy_implementation_path(self):
        for path, _ in self.implementation():
            with self.subTest(component=path.name):
                self.assertNotIn(
                    "scripts/qualification/",
                    path.read_text(),
                )


if __name__ == "__main__":
    unittest.main()
