"""Granular runtime Python module path qualification."""

import unittest
from pathlib import Path
from unittest.mock import patch

import test_gate_runtime as fixtures


FIRST = (
    "/nix/store/"
    + "a" * 32
    + "-python-first/lib/python3.13/site-packages"
)

SECOND = (
    "/nix/store/"
    + "b" * 32
    + "-python-second/lib/python3.13/site-packages"
)


class GateRuntimePythonPathTests(unittest.TestCase):

    def setUp(self):
        fixture = fixtures.GateRuntimeTests(
            "test_valid_runtime",
        )

        self.addCleanup(fixture.doCleanups)
        fixture.setUp()

        self.fixture = fixture
        self.environment = fixture.environment

    def observe(self, resolved=None):
        with patch(
            "tools.qualification_cache.gate_runtime"
            "._resolve_python_directory",
            side_effect=(
                resolved
                if resolved is not None
                else lambda path: path
            ),
            create=True,
        ):
            return self.fixture.observe()

    def key(self, resolved=None):
        result = self.observe(resolved)

        self.assertIsInstance(result, str)
        self.assertRegex(result, r"^[0-9a-f]{64}$")

        return result

    def test_pinned_pythonpath_accepted(self):
        self.environment["PYTHONPATH"] = FIRST

        self.key()

    def test_multiple_pinned_paths_accepted(self):
        self.environment["PYTHONPATH"] = f"{FIRST}:{SECOND}"

        self.key()

    def test_pythonpath_order_invalidates(self):
        self.environment["PYTHONPATH"] = f"{FIRST}:{SECOND}"
        original = self.key()

        self.environment["PYTHONPATH"] = f"{SECOND}:{FIRST}"

        self.assertNotEqual(original, self.key())

    def test_changed_resolved_path_invalidates(self):
        self.environment["PYTHONPATH"] = FIRST

        original = self.key(lambda path: Path(FIRST))
        changed = self.key(lambda path: Path(SECOND))

        self.assertNotEqual(original, changed)

    def test_unsafe_path_entries_rejected(self):
        for value in (
            ".",
            "relative/path",
            "/tmp/modules",
            f"{FIRST}:",
            f":{FIRST}",
            f"{FIRST}::{SECOND}",
            f"{FIRST}:/tmp/modules",
            f"{FIRST}/../other",
        ):
            with self.subTest(value=value):
                self.environment["PYTHONPATH"] = value

                self.assertIsNone(self.observe())

    def test_store_symlink_escape_rejected(self):
        self.environment["PYTHONPATH"] = FIRST

        self.assertIsNone(
            self.observe(
                lambda path: Path("/tmp/external"),
            ),
        )

    def test_unavailable_directory_rejected(self):
        self.environment["PYTHONPATH"] = FIRST

        def unavailable(path):
            raise FileNotFoundError("Unavailable directory")

        self.assertIsNone(self.observe(unavailable))

    def test_other_external_runtime_injection_rejected(self):
        self.environment["PYTHONPATH"] = FIRST
        self.environment["BASH_ENV"] = "/external/script"

        self.assertIsNone(self.observe())


if __name__ == "__main__":
    unittest.main()
