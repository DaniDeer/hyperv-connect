"""Strict, versioned project configuration for development qualification."""

import hashlib
import os
import re
import stat
import tomllib
from dataclasses import dataclass
from pathlib import Path


PROFILE_NAME = "qualification.toml"

MAX_PROFILE_BYTES = 16384
MAX_GATES = 16
MAX_COMMAND_ARGUMENTS = 32
MAX_ARGUMENT_LENGTH = 512

PROFILE_FIELDS = frozenset({
    "schema_version",
    "evidence_directory",
    "go_test_timeout_seconds",
    "go_process_timeout_seconds",
    "gates",
    "fresh_command",
    "cached_command",
})


class QualificationProfileError(ValueError):
    """Invalid or unavailable qualification profile."""


@dataclass(frozen=True)
class QualificationProfile:
    schema_version: int
    evidence_directory: str
    go_test_timeout_seconds: int
    go_process_timeout_seconds: int
    gates: tuple[str, ...]
    fresh_command: tuple[str, ...]
    cached_command: tuple[str, ...]
    identity: str
    cached_gates: tuple[str, ...] = ()


def _require(condition, message):
    if not condition:
        raise QualificationProfileError(message)


def _matches(value, pattern):
    return (
        isinstance(value, str)
        and 1 <= len(value) <= 64
        and re.fullmatch(pattern, value) is not None
    )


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
                "Invalid qualification profile file",
            )

            content = stream.read(MAX_PROFILE_BYTES + 1)

    except OSError as error:
        raise QualificationProfileError(
            "Cannot acquire qualification profile"
        ) from error

    return content


def _integer(value, minimum, maximum, message):
    _require(
        type(value) is int
        and minimum <= value <= maximum,
        message,
    )

    return value


def _gate_selection(value):
    _require(
        isinstance(value, list)
        and 1 <= len(value) <= MAX_GATES,
        "Invalid qualification gate selection",
    )

    _require(
        all(
            _matches(name, r"[a-z]+(?:-[a-z]+)*")
            for name in value
        ),
        "Invalid qualification gate name",
    )

    _require(
        len(set(value)) == len(value),
        "Duplicate qualification gate",
    )

    return tuple(value)


def _command(value, *, optional=False):
    _require(
        isinstance(value, list)
        and len(value) <= MAX_COMMAND_ARGUMENTS
        and (optional or bool(value)),
        "Invalid qualification command",
    )

    if not value:
        return ()

    _require(
        all(
            isinstance(argument, str)
            and 1 <= len(argument) <= MAX_ARGUMENT_LENGTH
            and bool(argument.strip())
            and argument.isprintable()
            for argument in value
        ),
        "Invalid qualification command argument",
    )

    _require(
        _matches(
            value[0],
            r"[A-Za-z0-9][A-Za-z0-9._+-]*",
        ),
        "Invalid qualification command executable",
    )

    return tuple(value)


def decode_profile(content, *, load_gates=None):
    """Decode validated profile values from bounded source bytes."""
    _require(
        isinstance(content, bytes)
        and 0 < len(content) <= MAX_PROFILE_BYTES,
        "Invalid qualification profile size",
    )

    try:
        value = tomllib.loads(content.decode("utf-8"))

    except (ValueError, RecursionError) as error:
        raise QualificationProfileError(
            "Invalid TOML qualification profile"
        ) from error

    identity = hashlib.sha256(content).hexdigest()

    version = value.get("schema_version")

    _require(
        type(version) is int and version in (1, 2),
        "Unsupported qualification profile schema",
    )

    fields = PROFILE_FIELDS

    if version == 2:
        fields = fields - {"gates"}

    _require(
        set(value) == fields,
        "Invalid qualification profile fields",
    )

    _require(
        _matches(
            value["evidence_directory"],
            r"(?:[a-z0-9]+(?:-[a-z0-9]+)*-)?qualification",
        ),
        "Invalid qualification evidence directory",
    )

    test_timeout = _integer(
        value["go_test_timeout_seconds"],
        1,
        3600,
        "Invalid Go test timeout",
    )

    process_timeout = _integer(
        value["go_process_timeout_seconds"],
        2,
        7200,
        "Invalid Go process timeout",
    )

    _require(
        process_timeout > test_timeout,
        "Go process timeout must exceed test timeout",
    )


    fresh = _command(value["fresh_command"])

    cached = _command(
        value["cached_command"],
        optional=True,
    )

    if version == 1:
        gates = _gate_selection(value["gates"])
        cached_gates = (
            ("tests",) if cached and "tests" in gates else ()
        )
    else:
        _require(
            callable(load_gates),
            "Missing authoritative quality gate manifest",
        )

        from tools.quality_gates.contract import GateManifestError

        try:
            manifest = load_gates()
        except GateManifestError as error:
            raise QualificationProfileError(
                "Invalid authoritative quality gate manifest"
            ) from error

        gates = tuple(gate.id for gate in manifest.gates)
        cached_gates = tuple(
            gate.id
            for gate in manifest.gates
            if cached
            and gate.cache == "local"
            and (
                gate.id != "tests"
                or gate.script == "scripts/verify-tests.sh"
            )
        )

        identity = hashlib.sha256(
            b"qualification-profile-v2\0"
            + hashlib.sha256(content).digest()
            + bytes.fromhex(manifest.identity)
        ).hexdigest()

    if cached:
        _require(
            bool(cached_gates),
            "Cached qualification requires an authorized gate",
        )

        _require(
            cached != fresh,
            "Cached and fresh commands must be distinct",
        )

    return QualificationProfile(
        schema_version=version,
        evidence_directory=value["evidence_directory"],
        go_test_timeout_seconds=test_timeout,
        go_process_timeout_seconds=process_timeout,
        gates=gates,
        fresh_command=fresh,
        cached_command=cached,
        identity=identity,
        cached_gates=cached_gates,
    )


def load_profile(root):
    """Acquire a bounded, validated and immutable project profile."""
    def acquire_gates():
        from tools.quality_gates.manifest import load_manifest

        return load_manifest(root)

    return decode_profile(
        _read_profile(root),
        load_gates=acquire_gates,
    )
