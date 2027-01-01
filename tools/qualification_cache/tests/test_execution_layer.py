"""Independent canonical and cached execution separation contracts."""

import ast
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from tools.development_support import evidence


ROOT = Path(__file__).resolve().parents[3]

GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)

SUCCESS_LOG = (
    "=== Race-enabled regression ===\n"
    "=== Coverage collection ===\n"
    "=== Coverage summary ===\n"
    "=== HTML coverage report ===\n"
    "All Go test checks passed.\n"
)


class CacheExecutionLayerTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)

        for name in (
            "scripts/verify-all.sh",
            "scripts/lib/quality-gates.sh",
            "quality-gates.toml",
            "tools/quality_gates/__init__.py",
            "tools/quality_gates/contract.py",
            "tools/quality_gates/manifest.py",
            "tools/quality_gates/plan.py",
            "tools/qualification_cache/verify-all.sh",
        ):
            source = (
                ROOT / "tools/quality_gates/tests/fixtures/six-gate-manifest.toml"
                if name == "quality-gates.toml"
                else ROOT / name
            )

            if source.is_file():
                destination = self.root / name
                destination.parent.mkdir(
                    parents=True,
                    exist_ok=True,
                )
                shutil.copyfile(source, destination)

        for gate in GATES:
            self.write(
                f"scripts/verify-{gate}.sh",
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

        self.environment = dict(os.environ)
        self.environment.pop("PYTHONPATH", None)
        self.environment["PATH"] = (
            str(self.root / "bin")
            + os.pathsep
            + self.environment["PATH"]
        )

    def write(self, name, content, executable=False):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

        if executable:
            path.chmod(0o755)

    def run_script(self, path, *arguments):
        return subprocess.run(
            ["bash", path, *arguments],
            cwd=self.root,
            env=self.environment,
            capture_output=True,
            text=True,
            check=False,
            timeout=30,
        )

    def assert_gate_order(self, output):
        observed = [
            line
            for line in output.splitlines()
            if line.startswith("=== Running ")
        ]

        self.assertEqual(
            observed,
            [
                f"=== Running verify-{gate}.sh ==="
                for gate in GATES
            ],
        )

    def test_fresh_execution_without_cache(self):
        shutil.rmtree(self.root / "tools/qualification_cache")

        result = self.run_script("scripts/verify-all.sh")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assert_gate_order(result.stdout)

        for gate in GATES:
            self.assertIn(f"gate-{gate}\n", result.stdout)

    def test_canonical_rejects_cache_option(self):
        result = self.run_script(
            "scripts/verify-all.sh",
            "--local-test-cache",
        )

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("cache-wrapper", result.stdout)
        self.assertNotIn("gate-infrastructure\n", result.stdout)

    def test_local_wrapper_preserves_gate_order(self):
        result = self.run_script(
            "tools/qualification_cache/verify-all.sh"
        )

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assert_gate_order(result.stdout)

        self.assertEqual(
            result.stdout.count("cache-wrapper\n"),
            1,
        )

        self.assertNotIn("gate-tests\n", result.stdout)

        for gate in GATES:
            if gate != "tests":
                self.assertIn(f"gate-{gate}\n", result.stdout)

        self.assertIn(
            "All 6 quality gates passed",
            result.stdout,
        )

    def test_local_wrapper_preserves_cache_failure(self):
        self.write(
            "tools/qualification_cache/gate.py",
            "raise SystemExit(7)\n",
        )

        result = self.run_script(
            "tools/qualification_cache/verify-all.sh"
        )

        self.assertEqual(result.returncode, 7)
        self.assertIn("gate-code\n", result.stdout)
        self.assertNotIn("gate-security\n", result.stdout)
        self.assertNotIn("All 6 quality gates passed", result.stdout)

    def test_public_evidence_contract(self):
        validate = getattr(
            evidence,
            "validate_test_log",
            None,
        )

        self.assertTrue(callable(validate))
        self.assertTrue(validate(SUCCESS_LOG))
        self.assertFalse(validate("All Go test checks passed.\n"))
        self.assertFalse(validate(""))
        self.assertFalse(validate(None))

    def test_commit_independent_of_cache_storage(self):
        source = (
            ROOT / "tools/qualification/commit.py"
        ).read_text()

        imports = [
            node.module or ""
            for node in ast.walk(ast.parse(source))
            if isinstance(node, ast.ImportFrom)
        ]

        self.assertFalse(
            any(
                name.startswith("tools.qualification_cache")
                for name in imports
            )
        )


if __name__ == "__main__":
    unittest.main()
