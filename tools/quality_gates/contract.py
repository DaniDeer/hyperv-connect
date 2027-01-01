"""Strict, versioned declarative quality gate configuration."""

import hashlib
import re
import tomllib
from dataclasses import dataclass


MAX_MANIFEST_BYTES = 65536
MAX_GATES = 64
MAX_ID_LENGTH = 64
MAX_SCRIPT_LENGTH = 512

MANIFEST_FIELDS = frozenset({
    "schema_version",
    "gates",
})

GATE_FIELDS = frozenset({
    "id",
    "package",
    "script",
    "cache",
})

CACHE_POLICIES = frozenset({
    "local",
    "never",
})


class GateManifestError(ValueError):
    """Invalid quality gate manifest."""


@dataclass(frozen=True)
class Gate:
    """Immutable quality gate declaration."""

    id: str
    package: str
    script: str
    cache: str


@dataclass(frozen=True)
class GateManifest:
    """Immutable, ordered quality gate manifest."""

    schema_version: int
    gates: tuple[Gate, ...]
    identity: str


def _require(condition, message):
    if not condition:
        raise GateManifestError(message)


def _identifier(value):
    _require(
        isinstance(value, str)
        and 1 <= len(value) <= MAX_ID_LENGTH
        and re.fullmatch(
            r"[a-z]+(?:-[a-z]+)*",
            value,
        ) is not None,
        "Invalid quality gate or package identity",
    )

    return value


def _script(value):
    _require(
        isinstance(value, str)
        and 1 <= len(value) <= MAX_SCRIPT_LENGTH
        and value.endswith(".sh"),
        "Invalid quality gate script path",
    )

    parts = value.split("/")

    _require(
        all(
            1 <= len(part) <= 255
            and re.fullmatch(
                r"[A-Za-z0-9][A-Za-z0-9._-]*",
                part,
            ) is not None
            for part in parts
        ),
        "Unsafe quality gate script path",
    )

    return value


def _cache_policy(value):
    _require(
        isinstance(value, str)
        and value in CACHE_POLICIES,
        "Invalid quality gate cache policy",
    )

    return value


def _decode_gate(value):
    _require(
        isinstance(value, dict)
        and set(value) == GATE_FIELDS,
        "Invalid quality gate fields",
    )

    return Gate(
        id=_identifier(value["id"]),
        package=_identifier(value["package"]),
        script=_script(value["script"]),
        cache=_cache_policy(value["cache"]),
    )


def decode_manifest(content):
    """Decode bounded source bytes into an immutable manifest."""
    _require(
        isinstance(content, bytes)
        and 0 < len(content) <= MAX_MANIFEST_BYTES,
        "Invalid quality gate manifest size",
    )

    try:
        value = tomllib.loads(content.decode("utf-8"))

    except (ValueError, RecursionError) as error:
        raise GateManifestError(
            "Invalid TOML quality gate manifest",
        ) from error

    _require(
        set(value) == MANIFEST_FIELDS,
        "Invalid quality gate manifest fields",
    )

    _require(
        type(value["schema_version"]) is int
        and value["schema_version"] == 1,
        "Unsupported quality gate manifest schema",
    )

    declarations = value["gates"]

    _require(
        isinstance(declarations, list)
        and 1 <= len(declarations) <= MAX_GATES,
        "Invalid quality gate selection",
    )

    gates = tuple(
        _decode_gate(declaration)
        for declaration in declarations
    )

    _require(
        len({gate.id for gate in gates}) == len(gates),
        "Duplicate quality gate identity",
    )

    _require(
        len({gate.script for gate in gates}) == len(gates),
        "Duplicate quality gate script",
    )

    return GateManifest(
        schema_version=1,
        gates=gates,
        identity=hashlib.sha256(content).hexdigest(),
    )
