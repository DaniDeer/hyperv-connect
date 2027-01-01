"""Independent development tooling gate ownership contracts."""

import unittest
from pathlib import Path


MODULE = (
    Path(__file__).resolve().parents[1]
    / "development_tooling"
)

COMPONENTS = (
    "verify-toolchain.sh",
    "verify-regressions.sh",
    "verify-environment.sh",
)


class DevelopmentToolingTests(unittest.TestCase):
    def test_independent_executable_components(self):
        for name in COMPONENTS:
            with self.subTest(component=name):
                path = MODULE / name
                self.assertTrue(path.is_file())
                self.assertTrue(path.stat().st_mode & 0o111)

    def test_wrapper_delegates_in_original_order(self):
        source = (MODULE / "verify.sh").read_text()

        positions = []

        for name in COMPONENTS:
            self.assertIn(name, source)
            positions.append(source.index(name))

        self.assertEqual(positions, sorted(positions))

    def test_regression_gate_isolation(self):
        path = MODULE / "verify-regressions.sh"
        self.assertTrue(path.is_file())

        commands = [
            line.strip()
            for line in path.read_text().splitlines()
            if line.startswith("python3 ")
        ]

        self.assertEqual(
            commands,
            [
                f"python3 -B -m unittest discover -s tools/{module}/tests -q"
                for module in (
                    "qualification",
                    "qualification_cache",
                    "development_support",
                    "quality_gates",
                )
            ],
        )
