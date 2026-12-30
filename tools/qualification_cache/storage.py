"""Local storage for successful Go test qualification evidence."""

import hashlib
import json
import os
import re
import stat
import tempfile
from dataclasses import dataclass
from pathlib import Path

from tools.development_support.evidence import (
    EvidenceError,
    MAX_LOG_BYTES,
    _read_evidence,
)

from tools.development_support.contracts import (
    _reject_constant,
    _unique_object,
)

from tools.development_support.repository import (
    RepositoryError,
    _file_status,
    _identity,
    _repository,
)


SCHEMA_VERSION = 1
MAX_ENTRY_BYTES = 2 * MAX_LOG_BYTES + 4096

COVERAGE_FILES = (
    "coverage.out",
    "summary.txt",
    "index.html",
)

LOG_STAGES = (
    "=== Race-enabled regression ===",
    "=== Coverage collection ===",
    "=== Coverage summary ===",
    "=== HTML coverage report ===",
    "All Go test checks passed.",
)

RECORD_FIELDS = {
    "schemaVersion",
    "key",
    "log",
    "logSHA256",
    "coverage",
}


@dataclass(frozen=True)
class CachedTestResult:
    key: str
    log: str
    coverage: dict


def _digest(value):
    return (
        isinstance(value, str)
        and re.fullmatch(r"[0-9a-f]{64}", value) is not None
    )


def _log_identity(log):
    return hashlib.sha256(
        log.encode("utf-8")
    ).hexdigest()


def _valid_log(log):
    if not isinstance(log, str):
        return False

    if not 0 < len(log.encode("utf-8")) <= MAX_LOG_BYTES:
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


def _coverage_identities(root):
    identities = {}

    for name in COVERAGE_FILES:
        path = f"dist/coverage/{name}"

        metadata = _file_status(root, path)

        if metadata is None or metadata.st_size <= 0:
            return None

        identities[name] = _identity(root, path)

    return identities


def _cache_directory(root, create):
    current = root

    for component in (
        ".git",
        "hvc-qualification-cache",
        "tests",
    ):
        current = current / component

        try:
            metadata = current.lstat()

        except FileNotFoundError:
            if not create or component == ".git":
                raise

            current.mkdir(mode=0o700)
            metadata = current.lstat()

        if not stat.S_ISDIR(metadata.st_mode):
            raise ValueError("Unsafe cache directory")

    return current


def _regular_entry(path):
    try:
        metadata = path.lstat()

    except FileNotFoundError:
        return False

    if not stat.S_ISREG(metadata.st_mode):
        raise ValueError("Unsafe cache entry")

    if metadata.st_nlink != 1:
        raise ValueError("Unexpected linked cache entry")

    return True


def _atomic_write(path, payload):
    temporary = None

    try:
        with tempfile.NamedTemporaryFile(
            mode="wb",
            prefix=".pending-",
            dir=path.parent,
            delete=False,
        ) as stream:
            temporary = Path(stream.name)

            stream.write(payload)
            stream.flush()
            os.fsync(stream.fileno())

        _regular_entry(path)

        os.replace(temporary, path)

    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def _valid_record(record, key):
    if not isinstance(record, dict):
        return False

    if set(record) != RECORD_FIELDS:
        return False

    if (
        type(record["schemaVersion"]) is not int
        or record["schemaVersion"] != SCHEMA_VERSION
        or record["key"] != key
        or not _valid_log(record["log"])
        or not _digest(record["logSHA256"])
        or record["logSHA256"] != _log_identity(record["log"])
    ):
        return False

    coverage = record["coverage"]

    return (
        isinstance(coverage, dict)
        and set(coverage) == set(COVERAGE_FILES)
        and all(_digest(value) for value in coverage.values())
    )


def store_success(root, key, log, exit_code):
    """Persist successful and complete test qualification evidence."""
    if (
        type(exit_code) is not int
        or exit_code != 0
        or not _digest(key)
    ):
        return False

    try:
        if not _valid_log(log):
            return False

        root = _repository(root)

        coverage = _coverage_identities(root)

        if coverage is None:
            return False

        record = {
            "schemaVersion": SCHEMA_VERSION,
            "key": key,
            "log": log,
            "logSHA256": _log_identity(log),
            "coverage": coverage,
        }

        payload = (
            json.dumps(
                record,
                sort_keys=True,
                separators=(",", ":"),
                ensure_ascii=False,
            )
            + "\n"
        ).encode("utf-8")

        if len(payload) > MAX_ENTRY_BYTES:
            return False

        directory = _cache_directory(root, create=True)
        path = directory / f"{key}.json"

        _regular_entry(path)
        _atomic_write(path, payload)

        return True

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
    ):
        return False


def load_success(root, key):
    """Return verified cached evidence or None."""
    if not _digest(key):
        return None

    try:
        root = _repository(root)

        directory = _cache_directory(root, create=False)
        path = directory / f"{key}.json"

        if not _regular_entry(path):
            return None

        payload = _read_evidence(path, MAX_ENTRY_BYTES)

        record = json.loads(
            payload,
            object_pairs_hook=_unique_object,
            parse_constant=_reject_constant,
        )

        if not _valid_record(record, key):
            return None

        if _coverage_identities(root) != record["coverage"]:
            return None

        return CachedTestResult(
            key=key,
            log=record["log"],
            coverage=dict(record["coverage"]),
        )

    except (
        EvidenceError,
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
    ):
        return None


def invalidate_success(root, key):
    """Discard reusable evidence after a failed execution."""
    if not _digest(key):
        return False

    try:
        root = _repository(root)

        directory = _cache_directory(root, create=False)
        path = directory / f"{key}.json"

        if _regular_entry(path):
            path.unlink()

        return True

    except FileNotFoundError:
        return True

    except (
        RepositoryError,
        OSError,
        ValueError,
    ):
        return False
