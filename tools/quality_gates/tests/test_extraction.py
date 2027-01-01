"""Independent infrastructure quality gate extraction regressions."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

WRAPPER = "scripts/verify-infrastructure.sh"

MODULE_REGRESSION = "unittest:tools/quality_gates/tests"

GATES = (
    (
        "tools/quality_gates/infrastructure/nix/verify.sh",
        (
            "nixfmt",
            "nix",
        ),
    ),
    (
        "tools/quality_gates/development_tooling/verify.sh",
        (
            "bash:just-toolchain-test.sh",
            "bash:just-recipes-test.sh",
            "bash:just-development-test.sh",
            "unittest:tools/qualification/tests",
            "unittest:tools/qualification_cache/tests",
            "unittest:tools/development_support/tests",
            MODULE_REGRESSION,
            "python:nix-store-maintenance-test.py",
            "python:nix-store-maintenance-boundary-test.py",
            "python:development-environment-test.py",
            "python:development-environment-boundary-test.py",
        ),
    ),
    (
        "tools/quality_gates/infrastructure/shell/verify.sh",
        (
            "shellcheck",
            "shfmt",
        ),
    ),
    (
        "tools/quality_gates/infrastructure/acceptance/verify-python.sh",
        (
            "python:network-probes-test.py",
            "python:network-performance-test.py",
            "python:recovery-test.py",
            "python:run-guest-test.py",
        ),
    ),
    (
        "tools/quality_gates/infrastructure/acceptance/verify-powershell.sh",
        (
            "pwsh:syntax",
            "pwsh:run-host-test.ps1",
            "pwsh:host-performance-test.ps1",
        ),
    ),
    (
        "tools/quality_gates/repository/verify.sh",
        (
            "actionlint",
        ),
    ),
)


FAKE_TOOL = """#!/bin/sh
set -eu

name="${0##*/}"

case "$name" in
    python3)
        if [ "${2:-}" = "-m" ]; then
            entry="unittest:${6}"
        else
            entry="python:${2##*/}"
        fi
        ;;
    pwsh)
        if [ "${4:-}" = "-Command" ]; then
            entry="pwsh:syntax"
        else
            entry="pwsh:${5##*/}"
        fi
        ;;
    *)
        entry="$name"
        ;;
esac

printf '%s\\n' "$entry" >> "$TRACE"

if [ "$name" = "${FAIL_COMMAND:-}" ]; then
    exit 17
fi
"""


class QualityGateExtractionTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.base = Path(temporary.name)
        self.root = self.base / "repository"
        self.root.mkdir()

        self.bin = self.base / "bin"
        self.bin.mkdir()

        self.trace = self.base / "trace.log"

        self.bash = shutil.which("bash")
        self.assertIsNotNone(self.bash)

        subprocess.run(
            ["git", "init", "--quiet", str(self.root)],
            check=True,
            capture_output=True,
        )

        self.write("example.nix", "{}\n")
        self.write("example.sh", "#!/usr/bin/env bash\n")

        self.write(
            ".github/workflows/check.yml",
            "name: example\n",
        )

        paths = (
            WRAPPER,
            *(path for path, _ in GATES),
            "tools/quality_gates/development_tooling/verify-toolchain.sh",
            "tools/quality_gates/development_tooling/verify-regressions.sh",
            "tools/quality_gates/development_tooling/verify-environment.sh",
        )

        for path in paths:
            source = ROOT / path

            if source.is_file():
                destination = self.root / path
                destination.parent.mkdir(
                    parents=True,
                    exist_ok=True,
                )
                shutil.copy2(source, destination)

        for name in (
            "just-toolchain-test.sh",
            "just-recipes-test.sh",
            "just-development-test.sh",
        ):
            self.write(
                f"tests/infrastructure/{name}",
                "#!/usr/bin/env bash\n"
                f"printf '%s\\n' 'bash:{name}' >> \"$TRACE\"\n",
            )

        for name in (
            "nixfmt",
            "nix",
            "python3",
            "shellcheck",
            "shfmt",
            "pwsh",
            "actionlint",
        ):
            path = self.bin / name
            path.write_text(FAKE_TOOL)
            path.chmod(0o755)

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
        return path

    def execute_gate(self, path, *, fail_command=""):
        self.trace.write_text("")

        environment = os.environ.copy()
        environment.update({
            "PATH": (
                str(self.bin)
                + os.pathsep
                + environment["PATH"]
            ),
            "TRACE": str(self.trace),
            "FAIL_COMMAND": fail_command,
        })

        result = subprocess.run(
            [self.bash, str(self.root / path)],
            cwd=self.base,
            env=environment,
            capture_output=True,
            text=True,
            timeout=10,
        )

        return result, tuple(
            self.trace.read_text().splitlines(),
        )

    def assert_success(self, result):
        self.assertEqual(
            result.returncode,
            0,
            result.stdout + result.stderr,
        )

    def test_standalone_gate_isolation(self):
        for path, expected in GATES:
            with self.subTest(gate=path):
                self.assertTrue(
                    (self.root / path).is_file(),
                    f"Missing standalone gate: {path}",
                )

                result, observed = self.execute_gate(path)

                self.assert_success(result)
                self.assertEqual(observed, expected)

    def test_wrapper_preserves_existing_order(self):
        result, observed = self.execute_gate(WRAPPER)

        self.assert_success(result)

        expected = tuple(
            entry
            for _, commands in GATES
            for entry in commands
            if entry != MODULE_REGRESSION
        )

        existing = tuple(
            entry
            for entry in observed
            if entry != MODULE_REGRESSION
        )

        self.assertEqual(existing, expected)

        self.assertIn(
            "All infrastructure checks passed.",
            result.stdout,
        )

    def test_wrapper_qualifies_module(self):
        result, observed = self.execute_gate(WRAPPER)

        self.assert_success(result)
        self.assertEqual(
            observed.count(MODULE_REGRESSION),
            1,
        )

    def test_wrapper_delegates_to_owned_modules(self):
        for path, _ in GATES:
            script = self.write(
                path,
                "#!/usr/bin/env bash\n"
                f"printf '%s\\n' '{path}' >> \"$TRACE\"\n",
            )
            script.chmod(0o755)

        result, observed = self.execute_gate(WRAPPER)

        self.assert_success(result)

        self.assertEqual(
            observed,
            tuple(path for path, _ in GATES),
        )

    def test_wrapper_stops_on_failure(self):
        result, observed = self.execute_gate(
            WRAPPER,
            fail_command="nix",
        )

        self.assertEqual(result.returncode, 17)
        self.assertEqual(observed, ("nixfmt", "nix"))

        self.assertNotIn(
            "All infrastructure checks passed.",
            result.stdout,
        )


if __name__ == "__main__":
    unittest.main()
