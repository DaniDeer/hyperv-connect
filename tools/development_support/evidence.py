"""Bounded qualification evidence acquisition."""

import os
import stat


CACHED_TEST_START = "=== Cached Go test evidence ==="
MAX_LOG_BYTES = 16 * 1024 * 1024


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
