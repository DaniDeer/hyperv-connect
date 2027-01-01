"""Conservative granular quality gate input identities."""

import hashlib
import json
import re
from dataclasses import asdict, dataclass


SCHEMA_VERSION = 1


@dataclass(frozen=True)
class GateInputScope:
    """Declared input scope of an independent quality gate."""

    gate_id: str
    script: str
    profile_identity: str
    required_paths: tuple[str, ...]
    excluded_roots: tuple[str, ...]
    excluded_suffixes: tuple[str, ...]


def _digest(value):
    return (
        isinstance(value, str)
        and re.fullmatch(r"[0-9a-f]{64}", value) is not None
    )


def _path(value):
    return (
        isinstance(value, str)
        and bool(value)
        and "\\" not in value
        and "\x00" not in value
        and all(
            part not in ("", ".", "..", ".git")
            for part in value.split("/")
        )
    )


def _suffix(value):
    return (
        isinstance(value, str)
        and re.fullmatch(r"\.[a-z0-9]+", value) is not None
    )


def _unique_tuple(value, validator):
    return (
        isinstance(value, tuple)
        and all(validator(item) for item in value)
        and len(set(value)) == len(value)
    )


def _valid_scope(scope):
    return (
        isinstance(scope, GateInputScope)
        and isinstance(scope.gate_id, str)
        and re.fullmatch(
            r"[a-z]+(?:-[a-z]+)*",
            scope.gate_id,
        ) is not None
        and _path(scope.script)
        and scope.script.endswith(".sh")
        and _digest(scope.profile_identity)
        and _unique_tuple(scope.required_paths, _path)
        and _unique_tuple(scope.excluded_roots, _path)
        and _unique_tuple(scope.excluded_suffixes, _suffix)
        and bool(scope.excluded_roots)
        == bool(scope.excluded_suffixes)
    )


def _valid_identity(value):
    return (
        isinstance(value, dict)
        and set(value) == {"mode", "sha256"}
        and type(value["mode"]) is int
        and 0 <= value["mode"] <= 0o7777
        and _digest(value["sha256"])
    )


def _excluded(name, scope):
    return (
        any(
            name.startswith(root + "/")
            for root in scope.excluded_roots
        )
        and name.endswith(scope.excluded_suffixes)
    )


def fingerprint_gate(scope, inventory, runtime_identity):
    """Return a gate fingerprint or None for unqualified inputs."""
    if (
        not _valid_scope(scope)
        or not _digest(runtime_identity)
        or not isinstance(inventory, dict)
        or not all(
            _path(name) and _valid_identity(identity)
            for name, identity in inventory.items()
        )
    ):
        return None

    required = {
        scope.script,
        "quality-gates.toml",
        *scope.required_paths,
    }

    if not required <= inventory.keys():
        return None

    selected = {
        name: identity
        for name, identity in inventory.items()
        if name in required or not _excluded(name, scope)
    }

    payload = {
        "schemaVersion": SCHEMA_VERSION,
        "scope": asdict(scope),
        "runtime": runtime_identity,
        "inputs": selected,
    }

    encoded = json.dumps(
        payload,
        sort_keys=True,
        separators=(",", ":"),
        ensure_ascii=True,
        allow_nan=False,
    ).encode("utf-8")

    return hashlib.sha256(encoded).hexdigest()
