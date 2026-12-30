"""Independent structured Go regression qualification tests."""

import json
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


from tools.qualification.test_runner import (
    RunnerError,
    build_test_command,
    verify_test_output,
)


PACKAGE = "example.test/framework"


def suite():
    return {
        "package": "./internal/framework",
        "red": ["TestPlanValid"],
        "controls": ["TestPlanInvalid"],
        "boundary": ["TestPlanBoundary"],
    }


def event(action, test=None):
    value = {
        "Action": action,
        "Package": PACKAGE,
    }

    if test is not None:
        value["Test"] = test

    return json.dumps(value)


def output(results, package_result="pass", repetitions=1):
    events = [event("start")]

    for _ in range(repetitions):
        for name, result in results:
            events.append(event("run", name))
            events.append(event(result, name))

    events.append(event(package_result))

    return "\n".join(events) + "\n"


class QualificationTestRunnerTests(unittest.TestCase):
    def accept(self, payload, phase, returncode=0, repetitions=1):
        try:
            verify_test_output(
                payload,
                suite(),
                phase,
                repetitions,
                returncode,
            )
        except RunnerError as error:
            self.fail(f"Valid test result rejected: {error}")

    def reject(self, payload, phase, returncode=0, repetitions=1):
        with self.assertRaises(RunnerError):
            verify_test_output(
                payload,
                suite(),
                phase,
                repetitions,
                returncode,
            )

    def test_exact_command(self):
        try:
            result = build_test_command(suite(), "red", 50, timeout_seconds=180)
        except RunnerError as error:
            self.fail(f"Valid command rejected: {error}")

        self.assertEqual(
            result,
            [
                "go",
                "test",
                "-mod=readonly",
                "-json",
                "-race",
                "-count=1",
                "-timeout=180s",
                "-run",
                "^(TestPlanValid|TestPlanInvalid)$",
                "./internal/framework",
            ],
        )

        boundary = build_test_command(suite(), "boundary", 50, timeout_seconds=180)

        self.assertIn("-count=50", boundary)

        self.assertIn(
            "^(TestPlanValid|TestPlanInvalid|TestPlanBoundary)$",
            boundary,
        )

    def test_valid_red(self):
        self.accept(
            output(
                [
                    ("TestPlanValid", "fail"),
                    ("TestPlanInvalid", "pass"),
                ],
                package_result="fail",
            ),
            "red",
            returncode=1,
        )

    def test_valid_green(self):
        self.accept(
            output(
                [
                    ("TestPlanValid", "pass"),
                    ("TestPlanInvalid", "pass"),
                ]
            ),
            "green",
        )

    def test_valid_boundary(self):
        self.accept(
            output(
                [
                    ("TestPlanValid", "pass"),
                    ("TestPlanInvalid", "pass"),
                    ("TestPlanBoundary", "pass"),
                ],
                repetitions=2,
            ),
            "boundary",
            repetitions=2,
        )

    def test_unexpected_red_pass(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "pass"),
                    ("TestPlanInvalid", "pass"),
                ]
            ),
            "red",
        )

    def test_failed_control(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "fail"),
                    ("TestPlanInvalid", "fail"),
                ],
                package_result="fail",
            ),
            "red",
            returncode=1,
        )

    def test_missing_selected_test(self):
        self.reject(
            output([("TestPlanValid", "pass")]),
            "green",
        )

    def test_skipped_test(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "skip"),
                    ("TestPlanInvalid", "pass"),
                ]
            ),
            "green",
        )

    def test_unselected_test(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "pass"),
                    ("TestPlanInvalid", "pass"),
                    ("TestUnexpected", "pass"),
                ]
            ),
            "green",
        )

    def test_build_failure_is_not_red(self):
        self.reject(
            event("build-fail") + "\n",
            "red",
            returncode=1,
        )

    def test_invalid_exit_code(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "fail"),
                    ("TestPlanInvalid", "pass"),
                ],
                package_result="fail",
            ),
            "red",
            returncode=2,
        )

    def test_incomplete_repetition_count(self):
        self.reject(
            output(
                [
                    ("TestPlanValid", "pass"),
                    ("TestPlanInvalid", "pass"),
                    ("TestPlanBoundary", "pass"),
                ]
            ),
            "boundary",
            repetitions=2,
        )

    def test_malformed_json(self):
        self.reject('{"Action":\n', "green")

    def test_invalid_command_parameters(self):
        for phase in ("unknown", "", "-run"):
            with self.subTest(phase=phase):
                with self.assertRaises(RunnerError):
                    build_test_command(suite(), phase, 1, timeout_seconds=180)

        value = suite()
        value["red"] = ["Test.*"]

        with self.assertRaises(RunnerError):
            build_test_command(value, "red", 1, timeout_seconds=180)


if __name__ == "__main__":
    unittest.main()
