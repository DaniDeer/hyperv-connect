"""Development environment declaration and runtime contracts."""

import json
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]


class DevelopmentEnvironmentTests(unittest.TestCase):
    def test_devcontainer_multiuser_contract(self):
        config = json.loads(
            (ROOT / ".devcontainer/devcontainer.json").read_text(
                encoding="utf-8"
            )
        )

        nix = config["features"]["ghcr.io/devcontainers/features/nix:1"]

        self.assertIs(nix["multiUser"], True)
        self.assertEqual(config["remoteUser"], "vscode")

        self.assertEqual(
            config["remoteEnv"]["GOTOOLCHAIN"],
            "local",
        )

        self.assertIn("flakes", nix["extraNixConfig"])
        self.assertIn("nix-command", nix["extraNixConfig"])

        self.assertNotIn(
            "trusted-users",
            nix["extraNixConfig"],
        )

    def test_coreutils_declared(self):
        source = (ROOT / "flake.nix").read_text(encoding="utf-8")

        self.assertRegex(
            source,
            r"(?m)^\s+coreutils\s*$",
            "Coreutils must be supplied by the pinned toolchain",
        )

    def test_bootstrap_required_tool_validation(self):
        source = (ROOT / ".devcontainer/bootstrap.sh").read_text(
            encoding="utf-8"
        )

        for tool in ("just", "python3", "du", "df"):
            self.assertIn(
                f'"$TOOLCHAIN/bin/{tool}" --version',
                source,
            )

    def test_bootstrap_gc_root_validation(self):
        source = (ROOT / ".devcontainer/bootstrap.sh").read_text(
            encoding="utf-8"
        )

        self.assertIn(
            "nix-store --query --roots",
            source,
            "Bootstrap must verify persistent toolchain ownership",
        )

    def test_documentation_git_scoped_sources(self):
        source = (
            ROOT / "tools/quality_gates/documentation/verify.sh"
        ).read_text(encoding="utf-8")

        self.assertNotIn(
            "path:$ROOT",
            source,
            "Documentation must not snapshot ignored workspace artifacts",
        )

        self.assertIn(".#zensical", source)
        self.assertIn(".#mermaid-runtime", source)

    def test_runtime_prerequisites(self):
        for command in (
            "nix",
            "nix-store",
            "git",
            "just",
            "python3",
            "du",
            "df",
            "mktemp",
        ):
            with self.subTest(command=command):
                self.assertIsNotNone(shutil.which(command))

        with tempfile.TemporaryDirectory(
            prefix="hvc-environment-test.",
            dir="/tmp",
        ) as directory:
            probe = Path(directory) / "probe"
            probe.write_text("test", encoding="utf-8")
            self.assertEqual(probe.read_text(), "test")

    def test_git_flake_excludes_local_artifacts(self):
        with tempfile.TemporaryDirectory(
            prefix="hvc-flake-source-test.",
            dir="/tmp",
        ) as directory:
            root = Path(directory)

            (root / "flake.nix").write_text(
                "{ outputs = { self }: {}; }\n",
                encoding="utf-8",
            )

            (root / ".gitignore").write_text(
                "dist/\nsite/\nlocal-marker.txt\n",
                encoding="utf-8",
            )

            (root / "tracked.txt").write_text(
                "initial\n",
                encoding="utf-8",
            )

            def git(*args):
                subprocess.run(
                    [
                        "git",
                        "-c", "user.name=Qualification",
                        "-c", "user.email=qualification@example.invalid",
                        "-c", "commit.gpgsign=false",
                        "-c", "core.hooksPath=/dev/null",
                        *args,
                    ],
                    cwd=root,
                    capture_output=True,
                    check=True,
                )

            git("init", "--quiet")
            git("add", "flake.nix", ".gitignore", "tracked.txt")
            git("commit", "--quiet", "-m", "Source fixture")

            (root / "tracked.txt").write_text(
                "modified tracked input\n",
                encoding="utf-8",
            )

            for name in ("dist", "site"):
                path = root / name
                path.mkdir()
                (path / "generated.txt").write_text(
                    "generated local artifact",
                    encoding="utf-8",
                )

            (root / "local-marker.txt").write_text(
                "synthetic excluded marker",
                encoding="utf-8",
            )

            (root / "untracked.txt").write_text(
                "untracked input",
                encoding="utf-8",
            )

            result = subprocess.run(
                [
                    "nix",
                    "flake",
                    "archive",
                    "--json",
                    "--no-update-lock-file",
                    ".",
                ],
                cwd=root,
                capture_output=True,
                text=True,
                check=False,
            )

            self.assertEqual(
                result.returncode,
                0,
                "Git flake source evaluation failed",
            )

            source = Path(json.loads(result.stdout)["path"])

            self.assertEqual(
                (source / "tracked.txt").read_text(),
                "modified tracked input\n",
            )

            for name in (
                ".git",
                "dist",
                "site",
                "local-marker.txt",
                "untracked.txt",
            ):
                self.assertFalse(
                    (source / name).exists(),
                    f"Unexpected workspace input in Nix snapshot: {name}",
                )


if __name__ == "__main__":
    unittest.main()
