"""Portable development environment bootstrap boundaries."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]


class DevelopmentEnvironmentBoundaryTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(
            prefix="hvc bootstrap fixture ",
        )

        self.addCleanup(directory.cleanup)

        base = Path(directory.name).resolve()

        self.root = base / "local repository"
        self.root.mkdir()

        container = self.root / ".devcontainer"
        container.mkdir()

        self.bootstrap = container / "bootstrap.sh"

        shutil.copyfile(
            ROOT / ".devcontainer/bootstrap.sh",
            self.bootstrap,
        )

        (self.root / "flake.lock").write_text(
            "{}\n",
            encoding="utf-8",
        )

        self.store_path = base / "toolchain"
        self.tools = self.store_path / "bin"
        self.tools.mkdir(parents=True)

        self.link = container / ".toolchain"
        self.link.symlink_to(
            self.store_path,
            target_is_directory=True,
        )

        commands = (
            "go",
            "gopls",
            "nixfmt",
            "pwsh",
            "golangci-lint",
            "just",
            "python3",
            "du",
            "df",
        )

        for command in commands:
            self.executable(
                self.tools / command,
                '#!/bin/sh\n'
                'test "${GOTOOLCHAIN:-}" = local\n',
            )

        self.mock = base / "mock-bin"
        self.mock.mkdir()

        self.executable(
            self.mock / "nix",
            "#!/bin/sh\nexit 0\n",
        )

        self.executable(
            self.mock / "nix-store",
            '#!/bin/sh\n'
            'printf "%s\\n" "$MOCK_GC_ROOT"\n'
            'exit "${MOCK_GC_STATUS:-0}"\n',
        )

        self.environment = os.environ.copy()
        self.environment.pop("GITHUB_TOKEN", None)

        self.environment["PATH"] = (
            str(self.mock) + os.pathsep + os.environ["PATH"]
        )

        self.environment["MOCK_GC_ROOT"] = (
            f"{self.link} -> {self.store_path}"
        )

        self.environment["MOCK_GC_STATUS"] = "0"

    @staticmethod
    def executable(path, content):
        path.write_text(content, encoding="utf-8")
        path.chmod(0o755)

    def bootstrap_result(self):
        return subprocess.run(
            ["bash", str(self.bootstrap)],
            cwd=self.root,
            env=self.environment,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_portable_bootstrap_with_spaces(self):
        result = self.bootstrap_result()

        self.assertEqual(
            result.returncode,
            0,
            result.stdout + result.stderr,
        )

        self.assertIn(
            "Development environment initialized successfully",
            result.stdout,
        )

    def test_missing_toolchain_gc_root(self):
        self.environment["MOCK_GC_ROOT"] = ""

        result = self.bootstrap_result()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("GC root missing", result.stderr)

    def test_unrelated_gc_root_is_not_accepted(self):
        self.environment["MOCK_GC_ROOT"] = (
            f"/unrelated/root -> {self.store_path}"
        )

        result = self.bootstrap_result()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("GC root missing", result.stderr)

    def test_gc_root_query_failure(self):
        self.environment["MOCK_GC_STATUS"] = "1"

        result = self.bootstrap_result()

        self.assertNotEqual(result.returncode, 0)

        self.assertNotIn(
            "Development environment initialized successfully",
            result.stdout,
        )

    def test_missing_required_tools(self):
        for command in ("just", "python3", "du", "df"):
            with self.subTest(command=command):
                path = self.tools / command
                content = path.read_text(encoding="utf-8")

                path.unlink()

                try:
                    result = self.bootstrap_result()

                    self.assertNotEqual(result.returncode, 0)

                    self.assertNotIn(
                        "Development environment initialized successfully",
                        result.stdout,
                    )

                finally:
                    self.executable(path, content)


if __name__ == "__main__":
    unittest.main()
