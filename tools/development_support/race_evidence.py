"""Validate complete successful Go race package execution evidence."""

import json
import math
from collections import Counter

from .contracts import _reject_constant, _unique_object
MAX_RACE_LOG_BYTES = 8 * 1024 * 1024


REPETITIONS = 3

EVENT_FIELDS = frozenset({
    "Time",
    "Action",
    "Package",
    "Test",
    "Elapsed",
    "Output",
})


def validate_race_package_log(package, log):
    """Require one complete package execution with repeated tests."""
    if not isinstance(package, str) or not package:
        return False

    if not isinstance(log, str) or not log.endswith("\n"):
        return False

    try:
        if not 0 < len(log.encode("utf-8")) <= MAX_RACE_LOG_BYTES:
            return False

        return _validate(package, log)

    except (ValueError, TypeError, UnicodeError, OverflowError,
            RecursionError):
        return False


def _validate(package, log):
    started = False
    completed = False
    active = set()
    repetitions = Counter()
    passed = False

    for line in log[:-1].split("\n"):
        if completed:
            return False

        event = json.loads(
            line,
            object_pairs_hook=_unique_object,
            parse_constant=_reject_constant,
        )

        if not isinstance(event, dict):
            return False

        if not set(event) <= EVENT_FIELDS:
            return False

        if event.get("Package") != package:
            return False

        action = event.get("Action")
        test = event.get("Test")

        if not isinstance(action, str):
            return False

        if "Test" in event and (
            not isinstance(test, str) or not test
        ):
            return False

        if "Time" in event and not isinstance(event["Time"], str):
            return False

        if "Elapsed" in event:
            elapsed = event["Elapsed"]
            if (
                type(elapsed) not in (int, float)
                or not math.isfinite(elapsed)
                or elapsed < 0
            ):
                return False

        if not started:
            if action != "start" or test is not None:
                return False
            started = True
            continue

        if action == "output":
            output = event.get("Output")
            if not isinstance(output, str):
                return False
            if test is None and "(cached)" in output:
                return False

        elif action == "run":
            if test is None or test in active:
                return False
            active.add(test)

        elif action in ("pause", "cont"):
            if test not in active:
                return False

        elif action in ("pass", "skip"):
            if test is None:
                if (
                    action != "pass"
                    or active
                    or not passed
                    or not repetitions
                    or any(
                        count != REPETITIONS
                        for count in repetitions.values()
                    )
                ):
                    return False

                completed = True

            else:
                if test not in active:
                    return False

                active.remove(test)

                if "/" not in test:
                    repetitions[test] += 1
                    passed |= action == "pass"

        else:
            return False

    return completed
