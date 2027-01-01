"""Independent committed gate plan migration contracts."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


class BaselinePlanTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)

        for module in ("quality_gates", "development_support"):
            shutil.copytree(
                ROOT / "tools" / module,
                self.root / "tools" / module,
                ignore=shutil.ignore_patterns(
                    "tests", "__pycache__"
                ),
            )

        for name in (
            "scripts/verify-all.sh",
            "scripts/lib/quality-gates.sh",
        ):
            target = self.root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / name, target)

        self.write(
            "bin/go",
            "#!/usr/bin/env bash\n"
            'case "$*" in\n'
            '  "env GOVERSION") echo go1.26.12 ;;\n'
            '  "env CGO_ENABLED") echo 1 ;;\n'
            "  *) exit 99 ;;\nesac\n",
        )

        for gate in ("original", "candidate"):
            self.write(
                f"scripts/verify-{gate}.sh",
                f"#!/usr/bin/env bash\necho executed-{gate}\n",
            )

        self.manifest("original")
        self.git("init", "-q")
        self.git("add", "--all")
        self.commit()

        self.baseline = self.git("rev-parse", "HEAD")
        self.manifest("candidate")

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
        path.chmod(0o755)

    def manifest(self, gate):
        (self.root / "quality-gates.toml").write_text(
            "schema_version = 1\n\n"
            "[[gates]]\n"
            f'id = "{gate}"\n'
            'package = "example"\n'
            f'script = "scripts/verify-{gate}.sh"\n'
            'cache = "never"\n'
        )

    def git(self, *arguments):
        return subprocess.run(
            ["git", "-C", str(self.root), *arguments],
            check=True,
            capture_output=True,
            text=True,
        ).stdout.strip()

    def commit(self):
        self.git(
            "-c", "user.name=Qualification",
            "-c", "user.email=qualification@example.invalid",
            "-c", "commit.gpgsign=false",
            "-c", "core.hooksPath=/dev/null",
            "commit", "-qm", "Declare fixture",
        )

    def execute(self, *arguments):
        environment = dict(os.environ)
        environment.pop("PYTHONPATH", None)
        environment["PATH"] = (
            str(self.root / "bin")
            + os.pathsep
            + environment["PATH"]
        )

        return subprocess.run(
            ["bash", "scripts/verify-all.sh", *arguments],
            cwd=self.root,
            env=environment,
            capture_output=True,
            text=True,
            timeout=10,
        )

    def test_candidate_remains_default(self):
        result = self.execute()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("executed-candidate", result.stdout)

    def test_committed_plan_executes_original_gate(self):
        result = self.execute("--baseline", self.baseline)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("executed-original", result.stdout)
        self.assertNotIn("executed-candidate", result.stdout)

    def test_baseline_execution_preserves_worktree_manifest(self):
        path = self.root / "quality-gates.toml"
        before = path.read_bytes()

        result = self.execute("--baseline", self.baseline)

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(path.read_bytes(), before)

    def test_stale_baseline_rejected(self):
        self.git("add", "--all")
        self.commit()

        result = self.execute("--baseline", self.baseline)

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("executed-", result.stdout)

    def test_missing_baseline_script_rejected(self):
        (self.root / "scripts/verify-original.sh").unlink()

        result = self.execute("--baseline", self.baseline)

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("executed-", result.stdout)

    def test_symbolic_revision_rejected(self):
        result = self.execute("--baseline", "HEAD")

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("executed-", result.stdout)

    def test_conflicting_option_rejected(self):
        result = self.execute(
            "--baseline", self.baseline, "--cached"
        )

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("executed-", result.stdout)
