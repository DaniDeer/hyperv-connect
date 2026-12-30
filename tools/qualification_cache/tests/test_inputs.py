"""Independent Go qualification cache input regressions."""

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

sys.path.insert(0, str(ROOT / "scripts/qualification"))

from tools.qualification_cache.inputs import fingerprint


class QualificationCacheInputsTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)

        self.environment = {
            "LANG": "C.UTF-8",
            "GOTOOLCHAIN": "local",
        }

        self.toolchain = {
            "go": "go1.26.12",
            "platform": "linux/amd64",
            "compiler": "test-compiler",
        }

        self.git("init", "-q")

        files = {
            "qualification-cache.toml": (
                ROOT / "qualification-cache.toml"
            ).read_text(),
            ".gitignore": (
                "/dist/\n"
                "/site/\n"
                "/.cache/\n"
                "/.devcontainer/.toolchain\n"
                "/local-input.txt\n"
            ),
            "go.mod": "module example.test/cache\n\ngo 1.26\n",
            "go.sum": "",
            "internal/framework/plan.go": "package framework\n",
            "internal/framework/plan_test.go": "package framework\n",
            "internal/framework/testdata/input.txt": "fixture",
            "scripts/verify-tests.sh": "#!/usr/bin/env bash\n",
            "scripts/qualification/phases.py": "# tooling\n",
            "tests/infrastructure/phases-test.py": "# tests\n",
            "AGENTS.md": "# Development instructions\n",
        }

        for path, content in files.items():
            self.write(path, content)

        self.git("add", "--all")
        self.commit("initial fixture")

    def git(self, *arguments):
        return subprocess.run(
            ["git", "-C", str(self.root), *arguments],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=True,
        )

    def commit(self, message):
        self.git(
            "-c", "user.name=Qualification Test",
            "-c", "user.email=qualification@example.test",
            "-c", "core.hooksPath=/dev/null",
            "-c", "commit.gpgsign=false",
            "commit", "-qm", message,
        )

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")
        return path

    def observe(self):
        return fingerprint(
            self.root,
            self.environment,
            self.toolchain,
        )

    def key(self):
        value = self.observe()

        self.assertIsInstance(value, str)
        self.assertRegex(value, r"^[0-9a-f]{64}$")

        return value

    def test_valid_fingerprint(self):
        self.assertEqual(self.key(), self.key())

    def test_changed_source(self):
        original = self.key()

        self.write(
            "internal/framework/plan.go",
            "package framework\n\nconst Version = 2\n",
        )

        self.assertNotEqual(original, self.key())

    def test_new_untracked_source(self):
        original = self.key()

        self.write(
            "internal/framework/extra.go",
            "package framework\n",
        )

        self.assertNotEqual(original, self.key())

    def test_removed_source(self):
        original = self.key()

        (self.root / "internal/framework/plan.go").unlink()

        self.assertNotEqual(original, self.key())

    def test_changed_fixture(self):
        original = self.key()

        self.write(
            "internal/framework/testdata/input.txt",
            "changed",
        )

        self.assertNotEqual(original, self.key())

    def test_changed_dependencies(self):
        original = self.key()

        self.write("go.sum", "changed dependency identity\n")

        self.assertNotEqual(original, self.key())

    def test_changed_gate(self):
        original = self.key()

        self.write(
            "scripts/verify-tests.sh",
            "#!/usr/bin/env bash\nexit 1\n",
        )

        self.assertNotEqual(original, self.key())

    def test_changed_permissions(self):
        original = self.key()

        path = self.root / "scripts/verify-tests.sh"
        path.chmod(0o755)

        self.assertNotEqual(original, self.key())

    def test_changed_toolchain(self):
        original = self.key()

        self.toolchain["compiler"] = "different compiler"

        self.assertNotEqual(original, self.key())

    def test_changed_environment(self):
        original = self.key()

        self.environment["LANG"] = "en_US.UTF-8"

        self.assertNotEqual(original, self.key())

    def test_shell_bookkeeping(self):
        original = self.key()

        self.environment["SHLVL"] = "5"
        self.environment["_"] = "/different/last-command"

        self.assertEqual(original, self.key())

    def test_commit_independent_identity(self):
        self.write(
            "internal/framework/extra.go",
            "package framework\n",
        )

        original = self.key()

        self.git("add", "--all")
        self.commit("commit identical inputs")

        self.assertEqual(original, self.key())

    def test_qualification_tooling_changes(self):
        original = self.key()

        self.write(
            "scripts/qualification/phases.py",
            "# modified tooling\n",
        )

        self.write(
            "tests/infrastructure/phases-test.py",
            "# modified tooling tests\n",
        )

        self.write(
            "scripts/qualification/new_tool.py",
            "# additional tooling\n",
        )

        self.assertEqual(original, self.key())

    def test_generated_outputs(self):
        original = self.key()

        self.write("dist/coverage/coverage.out", "coverage")
        self.write("dist/coverage/summary.txt", "summary")
        self.write("dist/coverage/index.html", "report")
        self.write("site/index.html", "documentation")

        self.assertEqual(original, self.key())

    def test_external_acceptance_inputs(self):
        names = (
            "HVC_ACCEPTANCE_PACKAGE_DIR",
            "HVC_ACCEPTANCE_PACKAGE_REVISION",
            "HVC_TEST_NATIVE_CONSOLE",
        )

        for name in names:
            with self.subTest(name=name):
                self.environment[name] = "configured"

                try:
                    self.assertIsNone(self.observe())

                finally:
                    self.environment.pop(name)

    def test_unknown_ignored_input(self):
        self.write("local-input.txt", "unqualified local input")

        self.assertIsNone(self.observe())

    def test_ignored_go_source(self):
        self.write("dist/example/generated.go", "package example\n")

        self.assertIsNone(self.observe())

    def test_symlink_input(self):
        path = self.root / "internal/framework/plan.go"
        path.unlink()
        path.symlink_to(self.root / "go.mod")

        self.assertIsNone(self.observe())

    def test_hidden_index_entry(self):
        self.git(
            "update-index",
            "--assume-unchanged",
            "internal/framework/plan.go",
        )

        self.assertIsNone(self.observe())

    def test_missing_toolchain_identity(self):
        self.toolchain.clear()

        self.assertIsNone(self.observe())


if __name__ == "__main__":
    unittest.main()
