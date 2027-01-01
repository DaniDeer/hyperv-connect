"""Bounded qualification evidence acquisition."""

import base64
import binascii
import hashlib
import os
import re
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


GENERIC_CACHE_PREFIX = "GATE-CACHE-EVIDENCE: "
MAX_GENERIC_LOG_BYTES = 512 * 1024


def encode_generic_gate_receipt(gate, key, log):
    """Encode independently qualified generic gate evidence."""
    _require(
        isinstance(gate, str)
        and re.fullmatch(r"[a-z]+(?:-[a-z]+)*", gate)
        is not None
        and len(gate) <= 64
        and isinstance(key, str)
        and re.fullmatch(r"[0-9a-f]{64}", key) is not None
        and isinstance(log, str)
        and "\0" not in log,
        "Invalid generic cached gate evidence",
    )

    payload = log.encode("utf-8")

    _require(
        0 < len(payload) <= MAX_GENERIC_LOG_BYTES,
        "Invalid generic cached log size",
    )

    encoded = base64.b64encode(payload).decode("ascii")
    digest = hashlib.sha256(payload).hexdigest()

    return (
        f"{GENERIC_CACHE_PREFIX}{encoded}\n"
        f"CACHED: verify-{gate}.sh "
        f"(input={key} log={digest})\n"
    )


def decode_generic_gate_receipt(payload_line, receipt_line):
    """Verify a complete generic cached gate evidence record."""
    _require(
        payload_line.startswith(GENERIC_CACHE_PREFIX),
        "Missing generic cache evidence",
    )

    match = re.fullmatch(
        r"CACHED: verify-([a-z]+(?:-[a-z]+)*)\.sh "
        r"\(input=([0-9a-f]{64}) log=([0-9a-f]{64})\)",
        receipt_line,
    )

    _require(match is not None, "Invalid generic cache receipt")

    gate, key, digest = match.groups()
    encoded = payload_line.removeprefix(GENERIC_CACHE_PREFIX)

    _require(
        0 < len(encoded) <= 4 * ((MAX_GENERIC_LOG_BYTES + 2) // 3),
        "Invalid generic cache payload size",
    )

    try:
        payload = base64.b64decode(encoded, validate=True)
        log = payload.decode("utf-8")

    except (ValueError, UnicodeError, binascii.Error) as error:
        raise EvidenceError(
            "Invalid generic cache payload"
        ) from error

    _require(
        hashlib.sha256(payload).hexdigest() == digest,
        "Generic cached log identity mismatch",
    )

    _require(
        encode_generic_gate_receipt(gate, key, log)
        == payload_line + "\n" + receipt_line + "\n",
        "Noncanonical generic cache evidence",
    )

    return gate
