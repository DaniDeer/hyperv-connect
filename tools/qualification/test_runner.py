"""Structured Go regression execution and result verification."""

import json
import re
from collections import Counter

from .contract import _valid_package, _unique_object


MAX_OUTPUT_SIZE = 64 * 1024 * 1024

PHASES = {"red", "green", "boundary"}

TEST_NAME = re.compile(r"Test[A-Z_0-9][A-Za-z0-9_]*")

PROCESS_FAILURE = re.compile(
    r"(?m)^\s*(?:"
    r"panic:|"
    r"fatal error:|"
    r"WARNING: DATA RACE|"
    r"testing: warning: no tests to run"
    r")"
)


class RunnerError(RuntimeError):
    """Regression qualification failure."""


def _require(condition, message):
    if not condition:
        raise RunnerError(message)


def _selection(suite, phase, repetitions):
    _require(
        isinstance(phase, str) and phase in PHASES,
        "Invalid qualification phase",
    )

    _require(
        type(repetitions) is int and 1 <= repetitions <= 100,
        "Invalid qualification repetition count",
    )

    _require(
        isinstance(suite, dict)
        and set(suite) == {"package", "red", "controls", "boundary"},
        "Invalid qualification suite",
    )

    _require(
        _valid_package(suite["package"]),
        "Invalid qualification package",
    )

    selected = {}
    seen = set()

    for group in ("red", "controls", "boundary"):
        names = suite[group]

        _require(
            isinstance(names, list)
            and (0 if group == "controls" else 1) <= len(names) <= 128,
            "Invalid test selection",
        )

        for name in names:
            _require(
                isinstance(name, str)
                and TEST_NAME.fullmatch(name) is not None,
                "Invalid Go test name",
            )

            _require(
                name not in seen,
                "Duplicate Go test selection",
            )

            seen.add(name)

            if group == "boundary" and phase != "boundary":
                continue

            selected[name] = (
                "fail" if phase == "red" and group == "red"
                else "pass"
            )

    count = repetitions if phase == "boundary" else 1

    return selected, count


def build_test_command(suite, phase, repetitions, *, timeout_seconds):
    """Build the exact declared Go regression command."""
    _require(
        type(timeout_seconds) is int
        and 1 <= timeout_seconds <= 3600,
        "Invalid Go test timeout",
    )

    selected, count = _selection(suite, phase, repetitions)

    pattern = "^(" + "|".join(selected) + ")$"

    return [
        "go",
        "test",
        "-mod=readonly",
        "-json",
        "-race",
        f"-count={count}",
        f"-timeout={timeout_seconds}s",
        "-run",
        pattern,
        suite["package"],
    ]


def _decode_event(line):
    try:
        value = json.loads(
            line,
            object_pairs_hook=_unique_object,
        )

    except (ValueError, RecursionError) as error:
        raise RunnerError("Invalid Go test JSON event") from error

    _require(
        isinstance(value, dict),
        "Expected Go test event object",
    )

    action = value.get("Action")
    package = value.get("Package")
    name = value.get("Test")

    _require(
        isinstance(action, str) and bool(action),
        "Invalid Go test event action",
    )

    _require(
        isinstance(package, str) and bool(package),
        "Missing Go test package identity",
    )

    if "Test" in value:
        _require(
            isinstance(name, str) and bool(name),
            "Invalid Go test event identity",
        )

    _require(
        not value.get("FailedBuild")
        and action not in {"build-output", "build-fail"},
        "Go test build failure",
    )

    if action == "output":
        content = value.get("Output")

        _require(
            isinstance(content, str),
            "Invalid Go test output event",
        )

        _require(
            PROCESS_FAILURE.search(content) is None,
            "Go test process failure",
        )

        _require(
            "race detected during execution of test" not in content,
            "Go race detector failure",
        )

    return action, package, name


class _TestObservation:
    def __init__(self, expected, repetitions, package_result):
        self.expected = expected
        self.repetitions = repetitions
        self.package_result = package_result

        self.package = None
        self.finished = False

        self.active = set()
        self.paused = set()
        self.counts = Counter()

    def observe(self, action, package, name):
        _require(
            not self.finished,
            "Unexpected event after package completion",
        )

        if self.package is None:
            _require(
                action == "start" and name is None,
                "Missing Go package start event",
            )

            self.package = package
            return

        _require(
            package == self.package,
            "Unexpected Go test package",
        )

        if name is None:
            self._package_event(action)
        else:
            self._test_event(action, name)

    def _package_event(self, action):
        if action == "output":
            return

        _require(
            action == self.package_result,
            "Unexpected Go package result",
        )

        _require(
            not self.active and not self.paused,
            "Incomplete Go test execution",
        )

        self.finished = True

    def _test_event(self, action, name):
        root = name.split("/", 1)[0]

        _require(
            root in self.expected,
            "Unselected Go test executed",
        )

        if action == "run":
            _require(
                name not in self.active,
                "Duplicate active Go test",
            )

            if name != root:
                _require(
                    root in self.active,
                    "Subtest executed without active parent",
                )

            self.active.add(name)
            return

        _require(
            name in self.active,
            "Go test event without active execution",
        )

        if action == "output":
            return

        if action == "pause":
            _require(
                name not in self.paused,
                "Duplicate Go test pause",
            )

            self.paused.add(name)
            return

        if action == "cont":
            _require(
                name in self.paused,
                "Go test continued without pause",
            )

            self.paused.remove(name)
            return

        _require(
            action in {"pass", "fail"},
            "Unexpected or skipped Go test result",
        )

        _require(
            name not in self.paused,
            "Paused Go test completed",
        )

        _require(
            not any(
                child.startswith(name + "/")
                for child in self.active
            ),
            "Go test completed before its subtests",
        )

        self.active.remove(name)

        if name == root:
            _require(
                action == self.expected[name],
                "Go test result differs from phase contract",
            )

            self.counts[name] += 1

            _require(
                self.counts[name] <= self.repetitions,
                "Unexpected Go test repetition",
            )

        elif action == "fail":
            _require(
                self.expected[root] == "fail",
                "Unexpected Go subtest failure",
            )

    def verify_complete(self):
        _require(
            self.finished,
            "Missing Go package completion",
        )

        _require(
            self.counts == {
                name: self.repetitions
                for name in self.expected
            },
            "Incomplete declared Go regression execution",
        )


def verify_test_output(output, suite, phase, repetitions, returncode):
    """Verify structured Go test outcomes against the phase contract."""
    selected, count = _selection(suite, phase, repetitions)

    expected_exit = 1 if phase == "red" else 0
    package_result = "fail" if phase == "red" else "pass"

    _require(
        type(returncode) is int and returncode == expected_exit,
        "Unexpected Go test process exit status",
    )

    _require(
        isinstance(output, str)
        and 0 < len(output) <= MAX_OUTPUT_SIZE
        and output.endswith("\n"),
        "Missing, oversized, or incomplete Go test output",
    )

    observation = _TestObservation(
        selected,
        count,
        package_result,
    )

    for line in output[:-1].split("\n"):
        observation.observe(*_decode_event(line))

    observation.verify_complete()
