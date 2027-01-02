"""Bounded, self-contained race package cache evidence."""

import base64
import hashlib
import re
import zlib

from .evidence import EvidenceError
from .race_evidence import (
    MAX_RACE_LOG_BYTES,
    validate_race_package_log,
)


RACE_RECEIPT_PREFIX = "RACE-PACKAGE-CACHE-EVIDENCE: "
MAX_COMPRESSED_BYTES = 2 * 1024 * 1024


def _require(condition):
    if not condition:
        raise EvidenceError("Invalid race package cache evidence")


def _valid_key(key):
    return (
        isinstance(key, str)
        and re.fullmatch(r"[0-9a-f]{64}", key) is not None
    )


def _valid_package(package):
    return (
        isinstance(package, str)
        and 0 < len(package) <= 512
        and "/" in package
        and all(
            re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._~+-]*", part)
            is not None
            for part in package.split("/")
        )
    )


def encode_race_receipt(package, key, log):
    """Produce a lossless receipt for complete package evidence."""
    _require(_valid_package(package))
    _require(_valid_key(key))
    _require(validate_race_package_log(package, log))

    raw = log.encode("utf-8")
    compressed = zlib.compress(raw)

    _require(len(compressed) <= MAX_COMPRESSED_BYTES)

    digest = hashlib.sha256(raw).hexdigest()
    payload = base64.b64encode(compressed).decode("ascii")

    return f"{RACE_RECEIPT_PREFIX}{package} {key} {digest} {payload}"


def decode_race_receipt(line):
    """Revalidate bounded evidence without accessing cache storage."""
    try:
        _require(isinstance(line, str))
        _require(
            len(line)
            <= len(RACE_RECEIPT_PREFIX) + 1024
            + 4 * ((MAX_COMPRESSED_BYTES + 2) // 3)
        )
        _require(line.startswith(RACE_RECEIPT_PREFIX))

        fields = line.removeprefix(RACE_RECEIPT_PREFIX).split(" ")
        _require(len(fields) == 4)

        package, key, digest, payload = fields

        _require(_valid_package(package))
        _require(_valid_key(key) and _valid_key(digest))

        compressed = base64.b64decode(payload, validate=True)
        _require(len(compressed) <= MAX_COMPRESSED_BYTES)
        _require(base64.b64encode(compressed).decode("ascii") == payload)

        decoder = zlib.decompressobj()
        raw = decoder.decompress(
            compressed, MAX_RACE_LOG_BYTES + 1
        )

        _require(len(raw) <= MAX_RACE_LOG_BYTES)
        _require(decoder.eof)
        _require(not decoder.unconsumed_tail)
        _require(not decoder.unused_data)
        _require(hashlib.sha256(raw).hexdigest() == digest)

        log = raw.decode("utf-8")
        _require(validate_race_package_log(package, log))

        return package, key, log

    except (ValueError, UnicodeError, zlib.error, TypeError) as error:
        raise EvidenceError(
            "Invalid race package cache evidence"
        ) from error
