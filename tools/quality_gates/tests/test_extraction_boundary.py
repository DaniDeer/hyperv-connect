"""Supplementary infrastructure gate ownership and execution boundaries."""

import subprocess
import unittest

import test_extraction as extraction


class QualityGateExtractionBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture = extraction.QualityGateExtractionTests(
            "test_wrapper_preserves_existing_order",
        )

        self.addCleanup(fixture.doCleanups)

        fixture.setUp()

        self.fixture = fixture

    def test_nix_gate_without_nix_files(self):
        (self.fixture.root / "example.nix").unlink()

        result, observed = self.fixture.execute_gate(
            extraction.GATES[0][0],
        )

        self.fixture.assert_success(result)
        self.assertEqual(observed, ("nix",))

    def test_nix_gate_preserves_file_selection(self):
        self.fixture.write(
            "tracked file.nix",
            "{}\n",
        )
        self.fixture.write(
            "deleted.nix",
            "{}\n",
        )

        subprocess.run(
            [
                "git",
                "-C",
                str(self.fixture.root),
                "add",
                "-f",
                "--",
                "tracked file.nix",
                "deleted.nix",
            ],
            check=True,
            capture_output=True,
        )

        (self.fixture.root / "deleted.nix").unlink()

        self.fixture.write("untracked.nix", "{}\n")
        self.fixture.write("ignored.nix", "{}\n")
        self.fixture.write(".gitignore", "ignored.nix\n")

        command = self.fixture.bin / "nixfmt"

        command.write_text(
            "#!/bin/sh\n"
            "set -eu\n"
            'shift\n'
            'for file in "$@"; do\n'
            '    printf "nixfmt:%s\\n" "$file" >> "$TRACE"\n'
            "done\n",
        )

        result, observed = self.fixture.execute_gate(
            extraction.GATES[0][0],
        )

        self.fixture.assert_success(result)

        self.assertEqual(observed[-1], "nix")

        self.assertCountEqual(
            observed[:-1],
            (
                "nixfmt:example.nix",
                "nixfmt:tracked file.nix",
                "nixfmt:untracked.nix",
            ),
        )

    def test_shell_syntax_failure_stops_analysis(self):
        self.fixture.write(
            "invalid.sh",
            "#!/usr/bin/env bash\nif\n",
        )

        result, observed = self.fixture.execute_gate(
            extraction.GATES[2][0],
        )

        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(observed, ())

    def test_shell_gate_excludes_ignored_files(self):
        self.fixture.write(".gitignore", "ignored.sh\n")

        self.fixture.write(
            "ignored.sh",
            "#!/usr/bin/env bash\nif\n",
        )

        result, observed = self.fixture.execute_gate(
            extraction.GATES[2][0],
        )

        self.fixture.assert_success(result)

        self.assertEqual(
            observed,
            ("shellcheck", "shfmt"),
        )

    def test_repository_gate_without_workflows(self):
        (
            self.fixture.root
            / ".github/workflows/check.yml"
        ).unlink()

        result, observed = self.fixture.execute_gate(
            extraction.GATES[5][0],
        )

        self.fixture.assert_success(result)
        self.assertEqual(observed, ())

        self.assertIn(
            "SKIP: No GitHub Actions workflows found.",
            result.stdout,
        )

    def test_standalone_gate_failure_propagation(self):
        commands = (
            "nixfmt",
            "python3",
            "shellcheck",
            "python3",
            "pwsh",
            "actionlint",
        )

        prefixes = (
            ("nixfmt",),
            (
                "bash:just-toolchain-test.sh",
                "bash:just-recipes-test.sh",
                "bash:just-development-test.sh",
                "unittest:tools/qualification/tests",
            ),
            ("shellcheck",),
            ("python:network-probes-test.py",),
            ("pwsh:syntax",),
            ("actionlint",),
        )

        for index, (path, _) in enumerate(extraction.GATES):
            with self.subTest(gate=path):
                result, observed = self.fixture.execute_gate(
                    path,
                    fail_command=commands[index],
                )

                self.assertEqual(result.returncode, 17)
                self.assertEqual(observed, prefixes[index])

    def test_wrapper_stops_at_each_failed_module(self):
        paths = tuple(
            path for path, _ in extraction.GATES
        )

        for failed in paths:
            with self.subTest(gate=failed):
                for path in paths:
                    script = self.fixture.write(
                        path,
                        "#!/usr/bin/env bash\n"
                        f"printf '%s\\n' '{path}' >> \"$TRACE\"\n"
                        + (
                            "exit 19\n"
                            if path == failed
                            else ""
                        ),
                    )

                    script.chmod(0o755)

                result, observed = self.fixture.execute_gate(
                    extraction.WRAPPER,
                )

                self.assertEqual(result.returncode, 19)

                self.assertEqual(
                    observed,
                    paths[:paths.index(failed) + 1],
                )

                self.assertNotIn(
                    "All infrastructure checks passed.",
                    result.stdout,
                )


if __name__ == "__main__":
    unittest.main()
