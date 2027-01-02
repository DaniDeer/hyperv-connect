"""Acquire declared race package build and runtime identities."""

import os
import subprocess

from tools.development_support.repository import (
    RepositoryError,
    _repository,
)
from tools.quality_gates.manifest import load_manifest

from .config import load_profile
from .gate_runtime import gate_runtime_identity
from .inputs import gate_source_inventory
from .race_identity import (
    acquire_binary_identity,
    fingerprint_package,
)
from .runtime import (
    _identity,
    _normalized_go_settings,
    _snapshot_runtime,
    _valid_go_settings,
    _valid_modules,
    _valid_tools,
)
from .storage import _digest


SCRIPT = "scripts/verify-tests.sh"


def _cache_declaration(root):
    manifest = load_manifest(root)

    if not any(
        gate.id == "tests"
        and gate.script == SCRIPT
        and gate.cache == "local"
        for gate in manifest.gates
    ):
        return None

    profile = load_profile(root)

    for declaration in profile.gates:
        if declaration.gate_id == "tests" and declaration.packages:
            return profile, declaration

    return None


def _runtime_identity(root, tools):
    runtime = gate_runtime_identity(root, tools)

    if not _digest(runtime):
        return None

    environment = dict(os.environ)
    context = _snapshot_runtime(root, environment)

    if not (
        _valid_go_settings(root, context.get("go"))
        and _valid_modules(context.get("modules"))
        and _valid_tools(context.get("tools"))
    ):
        return None

    context = dict(context)
    context["go"] = _normalized_go_settings(
        context["go"], environment
    )

    return _identity({
        "runtime": runtime,
        "goContext": context,
    })


def acquire_package_keys(root):
    """Return qualified keys for independently declared packages."""
    try:
        root = _repository(root)
        selected = _cache_declaration(root)

        if selected is None:
            return {}

        profile, declaration = selected

        runtime = _runtime_identity(
            root, declaration.runtime_tools
        )

        if not _digest(runtime):
            return {}

        inventory = gate_source_inventory(root)

        if inventory is None:
            return {}

        scope = declaration.scope_for(SCRIPT, profile.identity)
        keys = {}

        for package in declaration.packages:
            binary = acquire_binary_identity(root, package)

            if not _digest(binary):
                continue

            key = fingerprint_package(
                scope, inventory, runtime, package, binary
            )

            if _digest(key):
                keys[package] = key

        return keys

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
        TypeError,
        subprocess.SubprocessError,
    ):
        return {}
