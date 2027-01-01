"""Generic execution of independently declared quality gates."""

import os
import re
from dataclasses import dataclass
from pathlib import Path

from tools.development_support.evidence import (
    EvidenceError,
    MAX_LOG_BYTES,
    _read_evidence,
)
from tools.development_support.repository import (
    _file_status,
    _repository,
)

from .execution import _execute_script
from tools.quality_gates.manifest import load_manifest

from .config import load_profile
from .gate_inputs import fingerprint_gate
from .gate_runtime import gate_runtime_identity
from .inputs import gate_source_inventory
from .gate_storage import (
    invalidate_gate_success,
    load_gate_success,
    store_gate_success,
)
from .storage import _digest


@dataclass(frozen=True)
class GateExecutionResult:
    exit_code: int
    status: str
    key: str | None
    cache_saved: bool


def acquire_gate_key(root, gate, script):
    """Acquire the exact declared gate input and runtime identity."""
    try:
        profile = load_profile(root)

        if profile is None:
            return None

        manifest = load_manifest(root)

        declared_gate = next(
            (
                item for item in manifest.gates
                if item.id == gate
                and item.script == script
                and item.cache == "local"
            ),
            None,
        )

        if declared_gate is None or gate == "tests":
            return None

        declaration = next(
            (
                item for item in profile.gates
                if item.gate_id == gate
            ),
            None,
        )

        if declaration is None:
            return None

        inventory = gate_source_inventory(root)

        if inventory is None:
            return None

        runtime = gate_runtime_identity(
            root, declaration.runtime_tools
        )

        if not _digest(runtime):
            return None

        key = fingerprint_gate(
            declaration.scope_for(
                declared_gate.script, profile.identity
            ),
            inventory,
            runtime,
        )

        return key if _digest(key) else None

    except (OSError, ValueError):
        return None


def _execute_gate(root, script, log_path, output=None):
    return _execute_script(root, script, log_path, output)


def _validate_invocation(root, gate, script):
    if (
        not isinstance(gate, str)
        or not re.fullmatch(r"[a-z][a-z0-9-]{0,63}", gate)
        or not isinstance(script, str)
        or not script.endswith(".sh")
    ):
        raise ValueError("Invalid gate invocation")

    metadata = _file_status(root, script)

    if (
        metadata is None
        or metadata.st_nlink != 1
        or not os.access(root / script, os.X_OK)
    ):
        raise ValueError("Unsafe gate script")


def _load(root, gate, key):
    try:
        return load_gate_success(root, gate, key)
    except (OSError, ValueError):
        return None


def _invalidate(root, gate, key):
    if key is not None:
        try:
            invalidate_gate_success(root, gate, key)
        except (OSError, ValueError):
            pass


def _store(root, gate, script, log_path, key):
    if key is None:
        return False

    if acquire_gate_key(root, gate, script) != key:
        _invalidate(root, gate, key)
        return False

    try:
        log = _read_evidence(log_path, MAX_LOG_BYTES)

        return store_gate_success(
            root, gate, key, log, 0
        )

    except (EvidenceError, OSError, ValueError):
        return False


def run_gate(
    root,
    gate,
    script,
    log_path,
    *,
    fresh=False,
    output=None,
):
    """Execute or reuse an independently declared gate.

    Only output-free gates are supported by this cache.
    The orchestration layer owns cache authorization and
    canonical evidence rendering.
    """
    root = _repository(root)
    log_path = Path(log_path)

    _validate_invocation(root, gate, script)

    if os.path.lexists(log_path):
        raise ValueError("Execution log already exists")

    key = acquire_gate_key(root, gate, script)

    if key is not None and not fresh:
        cached = _load(root, gate, key)

        if cached is not None:
            current_key = acquire_gate_key(
                root, gate, script
            )

            if (
                current_key == key
                and _load(root, gate, key) == cached
            ):
                with log_path.open(
                    "x", encoding="utf-8", newline=""
                ) as stream:
                    stream.write(cached.log)

                return GateExecutionResult(
                    0, "cached", key, False
                )

            key = current_key

    _validate_invocation(root, gate, script)

    try:
        exit_code = _execute_gate(
            root, script, log_path, output
        )
    except (KeyboardInterrupt, OSError):
        _invalidate(root, gate, key)
        raise

    if (
        type(exit_code) is not int
        or not -255 <= exit_code <= 255
    ):
        _invalidate(root, gate, key)
        raise ValueError("Invalid gate execution exit status")

    if exit_code != 0:
        _invalidate(root, gate, key)

        return GateExecutionResult(
            exit_code, "executed", key, False
        )

    saved = _store(
        root, gate, script, log_path, key
    )

    return GateExecutionResult(
        0, "executed", key, saved
    )
