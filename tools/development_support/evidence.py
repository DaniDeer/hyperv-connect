"""Bounded qualification evidence acquisition."""

import os
import stat


CACHED_TEST_START = "=== Cached Go test evidence ==="
MAX_LOG_BYTES = 16 * 1024 * 1024

COVERAGE_FILES = (
    "coverage.out",
    "summary.txt",
    "index.html",
)


class EvidenceError(RuntimeError):
    """Invalid qualification evidence."""


def _require(condition, message):
    if not condition:
        raise EvidenceError(message)


def _read_evidence(path, limit):
    descriptor = os.open(
        path,
        os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
    )

    with os.fdopen(descriptor, "rb") as stream:
        _require(
            stat.S_ISREG(os.fstat(stream.fileno()).st_mode),
            "Invalid qualification evidence file",
        )

        payload = stream.read(limit + 1)

    _require(
        len(payload) <= limit,
        "Qualification evidence exceeds size limit",
    )

    return payload.decode("utf-8")


LOG_STAGES = (
    "=== Race-enabled regression ===",
    "=== Coverage collection ===",
    "=== Coverage summary ===",
    "=== HTML coverage report ===",
    "All Go test checks passed.",
)


def validate_test_log(log, *, limit=MAX_LOG_BYTES):
    """Validate successful canonical Go test evidence."""
    if not isinstance(log, str):
        return False

    if not 0 < len(log.encode("utf-8")) <= limit:
        return False

    lines = log.splitlines()

    if not lines or lines[-1] != LOG_STAGES[-1]:
        return False

    positions = []

    for stage in LOG_STAGES:
        if lines.count(stage) != 1:
            return False

        positions.append(lines.index(stage))

    return positions == sorted(positions)
