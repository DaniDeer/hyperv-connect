"""Boundary and actual Go execution regressions."""

import json
import os
import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name(
        "test_test_runner.py"
    ))
)

from tools.qualification.test_runner import (
    RunnerError,
    build_test_command,
    verify_test_output,
)


suite = fixtures["suite"]
event = fixtures["event"]
output = fixtures["output"]
PACKAGE = fixtures["PACKAGE"]


class QualificationTestRunnerBoundaryTests(unittest.TestCase):
    def accept(self, events):
        verify_test_output(
            "\n".join(events) + "\n",
            suite(),
            "green",
            1,
            0,
        )

    def reject(self, events, phase="green", returncode=0):
        with self.assertRaises(RunnerError):
            verify_test_output(
                "\n".join(events) + "\n",
                suite(),
                phase,
                1,
                returncode,
            )

    def test_parallel_subtest_sequence(self):
        self.accept([
            event("start"),
            event("run", "TestPlanValid"),
            event("run", "TestPlanValid/nested/case"),
            event("pause", "TestPlanValid/nested/case"),
            event("cont", "TestPlanValid/nested/case"),
            event("pass", "TestPlanValid/nested/case"),
            event("pass", "TestPlanValid"),
            event("run", "TestPlanInvalid"),
            event("pass", "TestPlanInvalid"),
            event("pass"),
        ])

    def test_subtest_without_parent(self):
        self.reject([
            event("start"),
            event("run", "TestPlanValid/nested"),
        ])

    def test_parent_finishes_before_subtest(self):
        self.reject([
            event("start"),
            event("run", "TestPlanValid"),
            event("run", "TestPlanValid/nested"),
            event("pass", "TestPlanValid"),
        ])

    def test_foreign_package_identity(self):
        self.reject([
            event("start"),
            json.dumps({
                "Action": "run",
                "Package": "foreign.test/package",
                "Test": "TestPlanValid",
            }),
        ])

    def test_duplicate_event_key(self):
        self.reject([
            '{"Action":"start","Action":"pass",'
            '"Package":"example.test/framework"}',
        ])

    def test_duplicate_package_completion(self):
        events = output([
            ("TestPlanValid", "pass"),
            ("TestPlanInvalid", "pass"),
        ]).splitlines()

        events.append(event("pass"))

        self.reject(events)

    def test_panic_and_race_are_not_red(self):
        for diagnostic in (
            "panic: unexpected failure\n",
            "panic: test timed out after 3m0s\n",
            "fatal error: concurrent map writes\n",
            "WARNING: DATA RACE\n",
        ):
            with self.subTest(diagnostic=diagnostic):
                self.reject([
                    event("start"),
                    event("run", "TestPlanValid"),
                    json.dumps({
                        "Action": "output",
                        "Package": PACKAGE,
                        "Test": "TestPlanValid",
                        "Output": diagnostic,
                    }),
                    event("fail", "TestPlanValid"),
                    event("run", "TestPlanInvalid"),
                    event("pass", "TestPlanInvalid"),
                    event("fail"),
                ], phase="red", returncode=1)

    def test_invalid_repetition_bounds(self):
        for count in (0, 101, True, "50"):
            with self.subTest(count=count):
                with self.assertRaises(RunnerError):
                    build_test_command(suite(), "boundary", count, timeout_seconds=180)

    def test_duplicate_test_selection(self):
        value = suite()
        value["boundary"] = list(value["red"])

        with self.assertRaises(RunnerError):
            build_test_command(value, "boundary", 1, timeout_seconds=180)

    def test_actual_go_red_green_boundary(self):
        with tempfile.TemporaryDirectory(
            prefix="hvc-go-runner-test."
        ) as directory:
            root = Path(directory)

            (root / "go.mod").write_text(
                "module example.test\n\ngo 1.26.0\n"
            )

            package = root / "internal/framework"
            package.mkdir(parents=True)

            source = package / "plan_test.go"

            environment = os.environ.copy()

            environment.update({
                "GOFLAGS": "",
                "GOWORK": "off",
                "GOTOOLCHAIN": "local",
                "CGO_ENABLED": "1",
            })

            for phase in ("red", "green", "boundary"):
                failure = (
                    't.Fatal("Expected independent RED")'
                    if phase == "red" else ""
                )

                source.write_text(
                    "package framework\n\n"
                    'import "testing"\n\n'
                    "func TestPlanValid(t *testing.T) {\n"
                    f"    {failure}\n"
                    "}\n\n"
                    "func TestPlanInvalid(t *testing.T) {}\n\n"
                    "func TestPlanBoundary(t *testing.T) {\n"
                    '    t.Run("nested/case", func(t *testing.T) {\n'
                    "        t.Parallel()\n"
                    "    })\n"
                    "}\n"
                )

                revisions = 2 if phase == "boundary" else 1

                result = subprocess.run(
                    build_test_command(suite(), phase, revisions, timeout_seconds=180),
                    cwd=root,
                    env=environment,
                    capture_output=True,
                    text=True,
                    timeout=210,
                    check=False,
                )

                try:
                    verify_test_output(
                        result.stdout,
                        suite(),
                        phase,
                        revisions,
                        result.returncode,
                    )
                except RunnerError as error:
                    self.fail(
                        f"{phase}: {error}\n"
                        f"{result.stdout}\n{result.stderr}"
                    )


if __name__ == "__main__":
    unittest.main()
