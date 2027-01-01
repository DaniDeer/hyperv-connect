"""Independent granular quality gate runtime regressions."""

import hashlib
import unittest

import test_inputs as fixtures

from tools.qualification_cache.gate_runtime import (
    _nix_tool_identity,
    gate_runtime_identity,
)


def digest(value):
    return hashlib.sha256(value.encode()).hexdigest()


class GateRuntimeTests(unittest.TestCase):

    def setUp(self):
        fixture = fixtures.QualificationCacheInputsTests(
            "test_valid_fingerprint",
        )

        self.addCleanup(fixture.doCleanups)
        fixture.setUp()

        self.fixture = fixture
        self.root = fixture.root

        self.tools = (
            "bash",
            "git",
            "python3",
            "shellcheck",
        )

        self.environment = {
            "PATH": "/nix/store/example/bin",
            "LANG": "C.UTF-8",
        }

        self.context = {
            "tools": {
                name: digest(name)
                for name in self.tools
            },
            "platform": digest("platform"),
            "temporary": digest("temporary-filesystem"),
            "temporaryVariables": [],
        }

    def snapshot(self, root, environment, tools):
        return self.context

    def observe(self):
        return gate_runtime_identity(
            self.root,
            self.tools,
            environment=self.environment,
            snapshot=self.snapshot,
        )

    def key(self):
        result = self.observe()

        self.assertIsInstance(result, str)
        self.assertRegex(result, r"^[0-9a-f]{64}$")

        return result

    def test_valid_runtime(self):
        self.key()

    def test_changed_tool(self):
        original = self.key()

        self.context["tools"]["shellcheck"] = digest("changed")

        self.assertNotEqual(original, self.key())

    def test_changed_environment(self):
        original = self.key()

        self.environment["LANG"] = "en_US.UTF-8"

        self.assertNotEqual(original, self.key())

    def test_changed_platform(self):
        original = self.key()

        self.context["platform"] = digest("changed platform")

        self.assertNotEqual(original, self.key())

    def test_changed_temporary_filesystem(self):
        original = self.key()

        self.context["temporary"] = digest("changed filesystem")

        self.assertNotEqual(original, self.key())

    def test_shell_bookkeeping_ignored(self):
        original = self.key()

        self.environment["SHLVL"] = "7"
        self.environment["_"] = "/previous/command"

        self.assertEqual(original, self.key())

    def test_normalized_nix_temporary_directory(self):
        self.context["temporaryVariables"] = [
            "NIX_BUILD_TOP",
            "TMPDIR",
        ]

        self.environment["NIX_BUILD_TOP"] = "/tmp/nix-shell.first"
        self.environment["TMPDIR"] = "/tmp/nix-shell.first"

        original = self.key()

        self.environment["NIX_BUILD_TOP"] = "/tmp/nix-shell.second"
        self.environment["TMPDIR"] = "/tmp/nix-shell.second"

        self.assertEqual(original, self.key())

    def test_changed_tool_selection(self):
        original = self.key()

        self.tools += ("shfmt",)
        self.context["tools"]["shfmt"] = digest("shfmt")

        self.assertNotEqual(original, self.key())

    def test_missing_tool_identity_rejected(self):
        del self.context["tools"]["shellcheck"]

        self.assertIsNone(self.observe())

    def test_invalid_runtime_identity_rejected(self):
        self.context["platform"] = "invalid"

        self.assertIsNone(self.observe())

    def test_incomplete_temporary_normalization_rejected(self):
        self.environment["NIX_BUILD_TOP"] = "/tmp/nix-shell.first"
        self.environment["TMPDIR"] = "/tmp/nix-shell.first"

        self.context["temporaryVariables"] = [
            "NIX_BUILD_TOP",
        ]

        self.assertIsNone(self.observe())

    def test_external_acceptance_environment_rejected(self):
        self.environment["HVC_ACCEPTANCE_PACKAGE_DIR"] = "/external"

        self.assertIsNone(self.observe())

    def test_external_runtime_injection_rejected(self):
        for name in (
            "BASH_ENV",
            "PYTHONPATH",
            "LD_PRELOAD",
            "GIT_CONFIG_COUNT",
        ):
            with self.subTest(name=name):
                self.environment[name] = "/external"

                self.assertIsNone(self.observe())

                del self.environment[name]

    def test_missing_mandatory_runtime_tool_rejected(self):
        self.tools = ("shellcheck",)

        self.assertIsNone(self.observe())

    def test_runtime_acquisition_failure_rejected(self):
        def broken_snapshot(*arguments):
            raise OSError("Runtime unavailable")

        self.assertIsNone(
            gate_runtime_identity(
                self.root,
                self.tools,
                environment=self.environment,
                snapshot=broken_snapshot,
            ),
        )

    def test_unpinned_executable_rejected(self):
        tool = self.fixture.write(
            "bin/example",
            "#!/bin/sh\nexit 0\n",
        )

        tool.chmod(0o755)

        with self.assertRaises(ValueError):
            _nix_tool_identity(
                {"PATH": str(tool.parent)},
                "example",
            )


if __name__ == "__main__":
    unittest.main()
