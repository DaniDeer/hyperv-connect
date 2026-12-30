"""Strict, versioned project configuration for qualification caching."""

import os
import re
import stat
import tomllib
from dataclasses import dataclass
from pathlib import Path

from tools.development_support.contracts import _valid_path


PROFILE_NAME = "qualification-cache.toml"
MAX_PROFILE_BYTES = 16384
MAX_ROOTS = 32

PROFILE_FIELDS = frozenset({
    "schema_version",
    "artifact_prefix",
    "cache_directory",
    "coverage_directory",
    "blocked_environment_prefixes",
    "retained_ignored_roots",
    "distribution_roots",
})


class CacheProfileError(ValueError):
    """Invalid or unavailable cache profile."""


@dataclass(frozen=True)
class CacheProfile:
    schema_version: int
    artifact_prefix: str
    cache_directory: str
    coverage_directory: str
    blocked_environment_prefixes: tuple[str, ...]
    retained_ignored_roots: tuple[str, ...]
    distribution_roots: tuple[str, ...]


def _require(condition, message):
    if not condition:
        raise CacheProfileError(message)


def _matches(value, pattern):
    return (
        isinstance(value, str)
        and 1 <= len(value) <= 64
        and re.fullmatch(pattern, value) is not None
    )


def _string_list(value, validator, *, allow_empty=False):
    _require(
        isinstance(value, list)
        and len(value) <= MAX_ROOTS
        and (allow_empty or bool(value)),
        "Invalid cache profile list",
    )

    _require(
        all(validator(item) for item in value),
        "Invalid cache profile list entry",
    )

    _require(
        len({item.casefold() for item in value}) == len(value),
        "Duplicate cache profile list entry",
    )

    return tuple(value)


def _read_profile(root):
    path = Path(root) / PROFILE_NAME

    try:
        descriptor = os.open(
            path,
            os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
        )

        with os.fdopen(descriptor, "rb") as stream:
            metadata = os.fstat(stream.fileno())

            _require(
                stat.S_ISREG(metadata.st_mode)
                and metadata.st_nlink == 1,
                "Invalid cache profile file",
            )

            content = stream.read(MAX_PROFILE_BYTES + 1)

    except OSError as error:
        raise CacheProfileError(
            "Cannot acquire cache profile"
        ) from error

    _require(
        0 < len(content) <= MAX_PROFILE_BYTES,
        "Invalid cache profile size",
    )

    try:
        return tomllib.loads(content.decode("utf-8"))

    except (ValueError, RecursionError) as error:
        raise CacheProfileError(
            "Invalid TOML cache profile"
        ) from error


def load_profile(root):
    """Load a bounded, validated and immutable cache profile."""
    value = _read_profile(root)

    _require(
        set(value) == PROFILE_FIELDS,
        "Invalid cache profile fields",
    )

    _require(
        type(value["schema_version"]) is int
        and value["schema_version"] == 1,
        "Unsupported cache profile schema",
    )

    _require(
        _matches(
            value["artifact_prefix"],
            r"[a-z0-9]+(?:-[a-z0-9]+)*",
        ),
        "Invalid project artifact prefix",
    )

    _require(
        _matches(
            value["cache_directory"],
            r"(?:[a-z0-9]+(?:-[a-z0-9]+)*-)?qualification-cache",
        ),
        "Invalid cache directory name",
    )

    _require(
        _valid_path(value["coverage_directory"]),
        "Invalid coverage directory",
    )

    return CacheProfile(
        schema_version=1,
        artifact_prefix=value["artifact_prefix"],
        cache_directory=value["cache_directory"],
        coverage_directory=value["coverage_directory"],
        blocked_environment_prefixes=_string_list(
            value["blocked_environment_prefixes"],
            lambda item: _matches(
                item,
                r"[A-Z][A-Z0-9_]*_",
            ),
        ),
        retained_ignored_roots=_string_list(
            value["retained_ignored_roots"],
            _valid_path,
            allow_empty=True,
        ),
        distribution_roots=_string_list(
            value["distribution_roots"],
            _valid_path,
            allow_empty=True,
        ),
    )
