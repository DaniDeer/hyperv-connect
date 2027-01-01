"""Atomic local storage for successful independent gate evidence."""

import json
import re
from dataclasses import dataclass

from tools.development_support.contracts import (
    _reject_constant,
    _unique_object,
)

from tools.development_support.evidence import (
    EvidenceError,
    MAX_LOG_BYTES,
    _read_evidence,
)

from tools.development_support.repository import (
    RepositoryError,
    _repository,
)

from .config import load_profile

from .storage import (
    MAX_ENTRY_BYTES,
    _atomic_write,
    _cache_directory,
    _digest,
    _log_identity,
    _regular_entry,
)


SCHEMA_VERSION = 1

RECORD_FIELDS = frozenset({
    "schemaVersion",
    "gate",
    "key",
    "exitCode",
    "log",
    "logSHA256",
})


@dataclass(frozen=True)
class CachedGateResult:
    """Verified successful gate evidence."""

    gate: str
    key: str
    log: str
    log_sha256: str


def _valid_gate(gate):
    return (
        isinstance(gate, str)
        and 1 <= len(gate) <= 64
        and re.fullmatch(
            r"[a-z]+(?:-[a-z]+)*",
            gate,
        ) is not None
    )


def _valid_log(log):
    return (
        isinstance(log, str)
        and bool(log.strip())
        and "\x00" not in log
        and len(log.encode("utf-8")) <= MAX_LOG_BYTES
    )


def _entry(root, gate, key, *, create):
    root = _repository(root)
    profile = load_profile(root)

    directory = _cache_directory(
        root,
        profile,
        create,
        namespace=("gates", gate),
    )

    return directory / f"{key}.json"


def _valid_record(record, gate, key):
    return (
        isinstance(record, dict)
        and set(record) == RECORD_FIELDS
        and type(record["schemaVersion"]) is int
        and record["schemaVersion"] == SCHEMA_VERSION
        and record["gate"] == gate
        and record["key"] == key
        and type(record["exitCode"]) is int
        and record["exitCode"] == 0
        and _valid_log(record["log"])
        and _digest(record["logSHA256"])
        and record["logSHA256"] == _log_identity(record["log"])
    )


def store_gate_success(root, gate, key, log, exit_code):
    """Persist successful gate evidence without persistent artifacts."""
    if (
        not _valid_gate(gate)
        or not _digest(key)
        or type(exit_code) is not int
        or exit_code != 0
    ):
        return False

    try:
        if not _valid_log(log):
            return False

        record = {
            "schemaVersion": SCHEMA_VERSION,
            "gate": gate,
            "key": key,
            "exitCode": exit_code,
            "log": log,
            "logSHA256": _log_identity(log),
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

        path = _entry(
            root,
            gate,
            key,
            create=True,
        )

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


def load_gate_success(root, gate, key):
    """Acquire verified successful gate evidence or return None."""
    if not _valid_gate(gate) or not _digest(key):
        return None

    try:
        path = _entry(
            root,
            gate,
            key,
            create=False,
        )

        if not _regular_entry(path):
            return None

        record = json.loads(
            _read_evidence(path, MAX_ENTRY_BYTES),
            object_pairs_hook=_unique_object,
            parse_constant=_reject_constant,
        )

        if not _valid_record(record, gate, key):
            return None

        return CachedGateResult(
            gate=gate,
            key=key,
            log=record["log"],
            log_sha256=record["logSHA256"],
        )

    except (
        EvidenceError,
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
        RecursionError,
    ):
        return None


def invalidate_gate_success(root, gate, key):
    """Invalidate previously qualified evidence for an input identity."""
    if not _valid_gate(gate) or not _digest(key):
        return False

    try:
        path = _entry(
            root,
            gate,
            key,
            create=False,
        )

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
