"""Strict, versioned project configuration for qualification caching."""

import hashlib
import os
import re
import stat
import tomllib
from dataclasses import dataclass
from pathlib import Path

from tools.development_support.contracts import _valid_path

from .gate_inputs import GateInputScope, _valid_scope


PROFILE_NAME = "qualification-cache.toml"
MAX_PROFILE_BYTES = 16384
MAX_UNIFIED_PROFILE_BYTES = 65536
MAX_GATES = 64

REQUIRED_RUNTIME_TOOLS = frozenset({
    "bash",
    "git",
    "python3",
})

GATE_FIELDS = frozenset({
    "id",
    "required_paths",
    "excluded_roots",
    "excluded_suffixes",
    "runtime_tools",
})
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
class GateCacheDeclaration:
    """Immutable generic input and runtime declaration."""

    gate_id: str
    required_paths: tuple[str, ...]
    excluded_roots: tuple[str, ...]
    excluded_suffixes: tuple[str, ...]
    runtime_tools: tuple[str, ...]
    packages: tuple[str, ...] = ()

    def scope_for(self, script, identity):
        scope = GateInputScope(
            gate_id=self.gate_id,
            script=script,
            profile_identity=identity,
            required_paths=self.required_paths,
            excluded_roots=self.excluded_roots,
            excluded_suffixes=self.excluded_suffixes,
        )

        _require(
            _valid_scope(scope),
            "Invalid granular cache input scope",
        )

        return scope


@dataclass(frozen=True)
class CacheProfile:
    schema_version: int
    artifact_prefix: str
    cache_directory: str
    coverage_directory: str
    blocked_environment_prefixes: tuple[str, ...]
    retained_ignored_roots: tuple[str, ...]
    distribution_roots: tuple[str, ...]
    gates: tuple[GateCacheDeclaration, ...] = ()
    identity: str = ""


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


def _read_profile_bytes(root, name, limit):
    path = Path(root) / name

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

            content = stream.read(limit + 1)

    except OSError as error:
        raise CacheProfileError(
            "Cannot acquire cache profile"
        ) from error

    _require(
        0 < len(content) <= limit,
        "Invalid cache profile size",
    )

    return content


def _decode_gate(value, identity):
    _require(
        isinstance(value, dict)
        and (
            set(value) == GATE_FIELDS
            or (
                value.get("id") == "tests"
                and set(value) == GATE_FIELDS | {"packages"}
            )
        ),
        "Invalid granular cache gate fields",
    )

    _require(
        _matches(value["id"], r"[a-z]+(?:-[a-z]+)*"),
        "Invalid granular cache gate identity",
    )

    packages = ()

    if "packages" in value:
        packages = _string_list(
            value["packages"],
            lambda item: (
                _valid_path(item)
                and "/" in item
                and all(
                    re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", part)
                    is not None
                    for part in item.split("/")
                )
            ),
        )

    declaration = GateCacheDeclaration(
        packages=packages,
        gate_id=value["id"],
        required_paths=_string_list(
            value["required_paths"],
            _valid_path,
            allow_empty=True,
        ),
        excluded_roots=_string_list(
            value["excluded_roots"],
            _valid_path,
            allow_empty=True,
        ),
        excluded_suffixes=_string_list(
            value["excluded_suffixes"],
            lambda item: _matches(item, r"[.][a-z0-9]+"),
            allow_empty=True,
        ),
        runtime_tools=_string_list(
            value["runtime_tools"],
            lambda item: _matches(
                item,
                r"[A-Za-z0-9][A-Za-z0-9._+-]*",
            ),
        ),
    )

    _require(
        REQUIRED_RUNTIME_TOOLS <= set(declaration.runtime_tools),
        "Missing mandatory runtime tools",
    )

    _require(
        not packages or "go" in declaration.runtime_tools,
        "Missing mandatory Go runtime tool",
    )

    declaration.scope_for("gate.sh", identity)

    return declaration


def _decode_gates(value, identity):
    _require(
        isinstance(value, list)
        and len(value) <= MAX_GATES,
        "Invalid granular cache gate selection",
    )

    gates = tuple(
        _decode_gate(gate, identity)
        for gate in value
    )

    _require(
        len({gate.gate_id for gate in gates}) == len(gates),
        "Duplicate granular cache gate",
    )

    return gates


def decode_profile(content):
    """Decode a versioned immutable unified cache profile."""
    _require(
        isinstance(content, bytes)
        and 0 < len(content) <= MAX_UNIFIED_PROFILE_BYTES,
        "Invalid cache profile size",
    )

    try:
        value = tomllib.loads(content.decode("utf-8"))

    except (ValueError, RecursionError) as error:
        raise CacheProfileError(
            "Invalid TOML cache profile"
        ) from error

    version = value.get("schema_version")

    _require(
        type(version) is int and version in (1, 2),
        "Unsupported cache profile schema",
    )

    fields = PROFILE_FIELDS
    identity = hashlib.sha256(content).hexdigest()
    gates = ()

    if version == 2:
        fields = fields | {"gates"}
    else:
        _require(
            len(content) <= MAX_PROFILE_BYTES,
            "Invalid legacy cache profile size",
        )

    _require(
        set(value) == fields,
        "Invalid cache profile fields",
    )

    if version == 2:
        gates = _decode_gates(value["gates"], identity)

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
        schema_version=version,
        gates=gates,
        identity=identity,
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


def load_profile(root):
    """Acquire one bounded cache configuration."""
    return decode_profile(
        _read_profile_bytes(
            root,
            PROFILE_NAME,
            MAX_UNIFIED_PROFILE_BYTES,
        )
    )
