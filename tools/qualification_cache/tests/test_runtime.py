"""Independent runtime cache eligibility regressions."""

import copy
import runpy
import sys
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from tools.qualification_cache.runtime import runtime_fingerprint


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_inputs.py"
        )
    )
)


class QualificationCacheRuntimeTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheInputsTests"
        ]

        self.fixture = fixture_class("test_valid_fingerprint")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root

        self.environment = {
            "PATH": "/qualified/toolchain/bin",
            "LANG": "C.UTF-8",
            "GOTOOLCHAIN": "local",
        }

        self.context = {
            "go": {
                "GOVERSION": "go1.26.12",
                "GOOS": "linux",
                "GOARCH": "amd64",
                "GOHOSTOS": "linux",
                "GOHOSTARCH": "amd64",
                "CGO_ENABLED": "1",
                "GOTOOLCHAIN": "local",
                "GOMOD": str(self.root / "go.mod"),
                "GOWORK": "",
                "GOFLAGS": "",
                "GOCACHEPROG": "",
                "CC": "gcc",
                "CXX": "g++",
            },
            "modules": {
                "Replace": [],
            },
            "tools": {
                "go": "qualified-go",
                "git": "qualified-git",
                "bash": "qualified-bash",
                "cc": "qualified-compiler",
                "cxx": "qualified-cxx",
            },
            "platform": "linux/amd64",
            "temporary": "qualified-temporary-filesystem",
        }

    def snapshot(self, root, environment):
        self.assertEqual(root, self.root)

        return copy.deepcopy(self.context)

    def observe(self):
        return runtime_fingerprint(
            self.root,
            environment=self.environment,
            snapshot=self.snapshot,
        )

    def key(self):
        key = self.observe()

        self.assertIsInstance(key, str)
        self.assertRegex(key, r"^[0-9a-f]{64}$")

        return key

    def test_valid_runtime(self):
        self.assertEqual(self.key(), self.key())

    def test_changed_effective_go_settings(self):
        original = self.key()

        self.context["go"]["GOEXPERIMENT"] = "different"

        self.assertNotEqual(original, self.key())

    def test_changed_compiler(self):
        original = self.key()

        self.context["tools"]["cc"] = "other-compiler"

        self.assertNotEqual(original, self.key())

    def test_changed_platform(self):
        original = self.key()

        self.context["platform"] = "different-kernel"

        self.assertNotEqual(original, self.key())

    def test_changed_temporary_filesystem(self):
        original = self.key()

        self.context["temporary"] = "different-filesystem"

        self.assertNotEqual(original, self.key())

    def test_changed_environment(self):
        original = self.key()

        self.environment["LANG"] = "en_US.UTF-8"

        self.assertNotEqual(original, self.key())

    def test_active_go_workspace(self):
        self.context["go"]["GOWORK"] = "/external/go.work"

        self.assertIsNone(self.observe())

    def test_custom_build_flags(self):
        self.context["go"]["GOFLAGS"] = "-overlay=/external.json"

        self.assertIsNone(self.observe())

    def test_external_build_cache_program(self):
        self.context["go"]["GOCACHEPROG"] = "/unknown/cache"

        self.assertIsNone(self.observe())

    def test_local_module_replacement(self):
        self.context["modules"]["Replace"] = [
            {
                "Old": {"Path": "example.test/module"},
                "New": {"Path": "../local-module"},
            }
        ]

        self.assertIsNone(self.observe())

    def test_versioned_module_replacement(self):
        original = self.key()

        self.context["modules"]["Replace"] = [
            {
                "Old": {"Path": "example.test/module"},
                "New": {
                    "Path": "example.test/replacement",
                    "Version": "v1.0.0",
                },
            }
        ]

        self.assertNotEqual(original, self.key())

    def test_wrong_module_root(self):
        self.context["go"]["GOMOD"] = "/other/go.mod"

        self.assertIsNone(self.observe())

    def test_disabled_cgo(self):
        self.context["go"]["CGO_ENABLED"] = "0"

        self.assertIsNone(self.observe())

    def test_missing_compiler_identity(self):
        del self.context["tools"]["cc"]

        self.assertIsNone(self.observe())

    def test_external_acceptance_execution(self):
        self.environment["HVC_ACCEPTANCE_PACKAGE_DIR"] = "/archive"

        self.assertIsNone(self.observe())

    def test_runtime_acquisition_failure(self):
        def unavailable(root, environment):
            raise OSError("toolchain unavailable")

        result = runtime_fingerprint(
            self.root,
            environment=self.environment,
            snapshot=unavailable,
        )

        self.assertIsNone(result)


if __name__ == "__main__":
    unittest.main()
