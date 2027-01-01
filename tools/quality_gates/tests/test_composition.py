"""Independent declarative quality gate orchestration regressions."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)

STANDARD = tuple(
    (
        gate,
        f"scripts/verify-{gate}.sh",
        "local" if gate == "tests" else "never",
    )
    for gate in GATES
)


class QualityGateCompositionTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)

        for name in (
            "scripts/verify-all.sh",
            "scripts/lib/quality-gates.sh",
            "tools/qualification_cache/verify-all.sh",
            "tools/quality_gates/__init__.py",
            "tools/quality_gates/contract.py",
            "tools/quality_gates/manifest.py",
            "tools/quality_gates/plan.py",
        ):
            target = self.root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, target)

        for gate, path, _ in STANDARD:
            self.write(
                path,
                f"#!/usr/bin/env bash\necho gate-{gate}\n",
                executable=True,
            )

        self.write(
            "tools/qualification_cache/gate.py",
            'print("cache-wrapper")\n'
            'print("PASS: verify-tests.sh (1s)")\n',
        )

        self.write(
            "bin/go",
            "#!/usr/bin/env bash\n"
            'case "$*" in\n'
            '  "env GOVERSION") echo go1.26.12 ;;\n'
            '  "env CGO_ENABLED") echo 1 ;;\n'
            "  *) exit 99 ;;\n"
            "esac\n",
            executable=True,
        )

        self.manifest(STANDARD)

    def write(self, name, content, executable=False):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

        if executable:
            path.chmod(0o755)

    def manifest(self, gates):
        lines = ["schema_version = 1"]

        for gate, path, policy in gates:
            lines.extend((
                "",
                "[[gates]]",
                f'id = "{gate}"',
                'package = "example"',
                f'script = "{path}"',
                f'cache = "{policy}"',
            ))

        self.write(
            "quality-gates.toml",
            "\n".join(lines) + "\n",
        )

    def execute(self, *, cached=False):
        environment = os.environ.copy()
        environment.pop("PYTHONPATH", None)

        environment["PATH"] = (
            str(self.root / "bin")
            + os.pathsep
            + environment["PATH"]
        )

        script = (
            "tools/qualification_cache/verify-all.sh"
            if cached
            else "scripts/verify-all.sh"
        )

        return subprocess.run(
            ["bash", script],
            cwd=self.root,
            env=environment,
            capture_output=True,
            text=True,
            timeout=10,
        )

    def assert_success(self, result):
        self.assertEqual(
            result.returncode,
            0,
            result.stdout + result.stderr,
        )

    def test_declared_order_and_script(self):
        self.write(
            "modules/verify-docs.sh",
            "#!/usr/bin/env bash\necho declared-documentation\n",
            executable=True,
        )

        self.manifest((
            ("documentation", "modules/verify-docs.sh", "never"),
            ("tests", "scripts/verify-tests.sh", "never"),
        ))

        result = self.execute()
        self.assert_success(result)

        observed = [
            line
            for line in result.stdout.splitlines()
            if line.startswith("=== Running ")
        ]

        self.assertEqual(
            observed,
            [
                "=== Running verify-documentation.sh ===",
                "=== Running verify-tests.sh ===",
            ],
        )

        self.assertIn("declared-documentation\n", result.stdout)
        self.assertNotIn("gate-documentation\n", result.stdout)
        self.assertIn("All 2 quality gates passed", result.stdout)

    def test_invalid_plan_prevents_all_execution(self):
        (self.root / "scripts/verify-documentation.sh").unlink()

        result = self.execute()

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("gate-infrastructure\n", result.stdout)
        self.assertNotIn("=== Running ", result.stdout)

    def test_missing_manifest_rejected(self):
        (self.root / "quality-gates.toml").unlink()

        result = self.execute()

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("=== Running ", result.stdout)

    def test_never_policy_executes_test_gate(self):
        self.manifest(
            tuple(
                (gate, path, "never")
                for gate, path, _ in STANDARD
            ),
        )

        result = self.execute(cached=True)
        self.assert_success(result)

        self.assertIn("gate-tests\n", result.stdout)
        self.assertNotIn("cache-wrapper\n", result.stdout)

    def test_alternate_test_script_executes_fresh(self):
        path = "modules/verify-tests.sh"

        self.write(
            path,
            "#!/usr/bin/env bash\necho alternate-tests\n",
            executable=True,
        )

        self.manifest(
            tuple(
                (gate, path, policy)
                if gate == "tests"
                else (gate, script, policy)
                for gate, script, policy in STANDARD
            ),
        )

        result = self.execute(cached=True)
        self.assert_success(result)

        self.assertIn("alternate-tests\n", result.stdout)
        self.assertNotIn("cache-wrapper\n", result.stdout)

    def test_existing_local_policy_uses_cache(self):
        result = self.execute(cached=True)
        self.assert_success(result)

        self.assertEqual(
            result.stdout.count("cache-wrapper\n"),
            1,
        )
        self.assertNotIn("gate-tests\n", result.stdout)

    def test_non_test_local_policy_executes_fresh(self):
        self.manifest(
            tuple(
                (gate, path, "local")
                for gate, path, _ in STANDARD
            ),
        )

        result = self.execute(cached=True)
        self.assert_success(result)

        self.assertEqual(
            result.stdout.count("cache-wrapper\n"),
            1,
        )

        for gate in GATES:
            if gate != "tests":
                self.assertIn(
                    f"gate-{gate}\n",
                    result.stdout,
                )

    def test_failed_gate_preserves_exit_code(self):
        self.write(
            "scripts/verify-infrastructure.sh",
            "#!/usr/bin/env bash\nexit 19\n",
            executable=True,
        )

        result = self.execute()

        self.assertEqual(result.returncode, 19)
        self.assertNotIn("gate-formatting\n", result.stdout)
        self.assertNotIn("All 6 quality gates passed", result.stdout)

    def test_fresh_execution_without_cache_module(self):
        shutil.rmtree(
            self.root / "tools/qualification_cache",
        )

        result = self.execute()
        self.assert_success(result)

        self.assertIn("gate-tests\n", result.stdout)

    def test_invalid_cached_plan_prevents_all_execution(self):
        (self.root / "quality-gates.toml").unlink()

        result = self.execute(cached=True)

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("=== Running ", result.stdout)
        self.assertNotIn("cache-wrapper\n", result.stdout)


if __name__ == "__main__":
    unittest.main()
