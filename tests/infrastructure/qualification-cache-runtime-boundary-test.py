"""Supplementary runtime cache identity boundaries."""

import runpy
import unittest
from pathlib import Path


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "qualification-cache-runtime-test.py"
        )
    )
)

from cache_runtime import TEMPORARY_VARIABLES


class QualificationCacheRuntimeBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheRuntimeTests"
        ]

        self.fixture = fixture_class("test_valid_runtime")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.environment = self.fixture.environment
        self.context = self.fixture.context
        self.observe = self.fixture.observe
        self.key = self.fixture.key

    def temporary(self, path):
        for name in TEMPORARY_VARIABLES:
            self.environment[name] = path

        self.context["temporaryVariables"] = sorted(
            TEMPORARY_VARIABLES
        )

    def test_equivalent_nix_temporary_directories(self):
        self.temporary("/tmp/nix-shell.first")
        original = self.key()

        self.temporary("/tmp/nix-shell.second")

        self.assertEqual(original, self.key())

    def test_changed_temporary_filesystem_invalidates(self):
        self.temporary("/tmp/nix-shell.first")
        original = self.key()

        self.context["temporary"] = "different-device"

        self.assertNotEqual(original, self.key())

    def test_inconsistent_temporary_directories(self):
        self.temporary("/tmp/nix-shell.first")

        self.environment["TMPDIR"] = "/another/path"

        self.assertIsNone(self.observe())

    def test_custom_path_not_normalized(self):
        self.environment["TMPDIR"] = "/custom/first"
        original = self.key()

        self.environment["TMPDIR"] = "/custom/second"

        self.assertNotEqual(original, self.key())

    def test_incomplete_normalization_selection(self):
        self.temporary("/tmp/nix-shell.first")

        self.context["temporaryVariables"].remove("TMPDIR")

        self.assertIsNone(self.observe())

    def test_cross_compilation_bypass(self):
        self.context["go"]["GOARCH"] = "arm64"

        self.assertIsNone(self.observe())

    def test_nonlocal_toolchain_bypass(self):
        self.context["go"]["GOTOOLCHAIN"] = "auto"

        self.assertIsNone(self.observe())

    def test_invalid_module_replacement(self):
        self.context["modules"]["Replace"] = [
            {"New": {"Path": "example.test/module", "Version": ""}}
        ]

        self.assertIsNone(self.observe())

    def test_explicit_workspace_disabled(self):
        self.context["go"]["GOWORK"] = "off"

        self.assertIsNotNone(self.observe())



    def test_generated_compiler_work_path(self):
        self.temporary("/tmp/nix-shell.first")

        self.context["go"]["GOGCCFLAGS"] = (
            "-fPIC "
            "-ffile-prefix-map=/tmp/nix-shell.first/"
            "go-build123=/tmp/go-build -pthread"
        )

        original = self.key()

        self.temporary("/tmp/nix-shell.second")

        self.context["go"]["GOGCCFLAGS"] = (
            "-fPIC "
            "-ffile-prefix-map=/tmp/nix-shell.second/"
            "go-build456=/tmp/go-build -pthread"
        )

        self.assertEqual(original, self.key())

    def test_custom_compiler_mapping_invalidates(self):
        self.context["go"]["GOGCCFLAGS"] = (
            "-ffile-prefix-map=/external/first=/source"
        )

        original = self.key()

        self.context["go"]["GOGCCFLAGS"] = (
            "-ffile-prefix-map=/external/second=/source"
        )

        self.assertNotEqual(original, self.key())

    def test_compiler_option_changes_invalidate(self):
        self.context["go"]["GOGCCFLAGS"] = "-fPIC -O1"

        original = self.key()

        self.context["go"]["GOGCCFLAGS"] = "-fPIC -O2"

        self.assertNotEqual(original, self.key())


if __name__ == "__main__":
    unittest.main()
