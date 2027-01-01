"""Runtime identities for independent cached quality gates."""

import os
import re
import shutil
from pathlib import Path

from tools.development_support.repository import (
    RepositoryError,
    _repository,
)

from .config import REQUIRED_RUNTIME_TOOLS, load_profile
from .gate_inputs import _digest

from .inputs import (
    SHELL_BOOKKEEPING,
    _external_execution_requested,
    _string_mapping,
)

from .runtime import (
    _identity,
    _normalized_environment,
    _platform_identity,
    _temporary_context,
    _tool_identity,
)


SCHEMA_VERSION = 2

EXTERNAL_RUNTIME_VARIABLES = frozenset({
    "BASH_ENV",
    "ENV",
    "PYTHONHOME",
    "LD_PRELOAD",
    "LD_LIBRARY_PATH",
    "GIT_CONFIG_COUNT",
    "GIT_CONFIG_PARAMETERS",
    "GIT_DIR",
    "GIT_WORK_TREE",
    "GIT_INDEX_FILE",
})


def _valid_tools(tools):
    return (
        isinstance(tools, tuple)
        and bool(tools)
        and all(
            isinstance(name, str)
            and re.fullmatch(
                r"[A-Za-z0-9][A-Za-z0-9._+-]*",
                name,
            ) is not None
            for name in tools
        )
        and len(set(tools)) == len(tools)
        and REQUIRED_RUNTIME_TOOLS <= set(tools)
    )


def _nix_tool_identity(environment, name):
    selected = shutil.which(
        name,
        path=environment.get("PATH"),
    )

    if selected is None:
        raise ValueError("Runtime tool unavailable")

    executable = Path(selected).resolve(strict=True)

    if re.fullmatch(
        r"/nix/store/[0-9a-z]{32}-[^/]+/.+",
        str(executable),
    ) is None:
        raise ValueError(
            "Runtime tool is outside the pinned Nix store",
        )

    return _tool_identity(
        environment,
        str(executable),
    )


def _store_path(value):
    return (
        isinstance(value, str)
        and bool(value)
        and value.isprintable()
        and re.fullmatch(
            r"/nix/store/[0-9a-z]{32}-[^/]+(?:/[^/]+)*",
            value,
        ) is not None
        and all(
            part not in ("", ".", "..")
            for part in value.split("/")[1:]
        )
    )


def _resolve_python_directory(path):
    resolved = path.resolve(strict=True)

    if not resolved.is_dir():
        raise ValueError(
            "Python runtime path is not a directory",
        )

    return resolved


def _pinned_python_path(environment):
    value = environment.get("PYTHONPATH")

    if not value:
        return ()

    resolved_entries = []

    for entry in value.split(os.pathsep):
        if not _store_path(entry):
            raise ValueError(
                "Python runtime path is outside the pinned Nix store",
            )

        resolved = str(
            _resolve_python_directory(Path(entry)),
        )

        if not _store_path(resolved):
            raise ValueError(
                "Python runtime path escapes the pinned Nix store",
            )

        resolved_entries.append(resolved)

    return tuple(resolved_entries)


def _snapshot_gate_runtime(root, environment, tools):
    temporary, variables = _temporary_context(environment)

    return {
        "tools": {
            name: _nix_tool_identity(environment, name)
            for name in tools
        },
        "platform": _platform_identity(),
        "temporary": temporary,
        "temporaryVariables": variables,
    }


def _valid_context(context, tools):
    return (
        isinstance(context, dict)
        and set(context) == {
            "tools",
            "platform",
            "temporary",
            "temporaryVariables",
        }
        and isinstance(context["tools"], dict)
        and set(context["tools"]) == set(tools)
        and all(
            _digest(value)
            for value in context["tools"].values()
        )
        and _digest(context["platform"])
        and _digest(context["temporary"])
        and isinstance(
            context["temporaryVariables"],
            list,
        )
    )


def gate_runtime_identity(
    root,
    tools,
    *,
    environment=None,
    snapshot=None,
):
    """Acquire a granular runtime identity or return None."""
    if environment is None:
        environment = dict(os.environ)

    if snapshot is None:
        snapshot = _snapshot_gate_runtime

    try:
        root = _repository(root)
        profile = load_profile(root)

        if (
            not _valid_tools(tools)
            or not _string_mapping(environment)
            or not environment.get("PATH")
            or _external_execution_requested(
                environment,
                profile,
            )
            or any(
                environment.get(name)
                for name in EXTERNAL_RUNTIME_VARIABLES
            )
        ):
            return None

        python_paths = _pinned_python_path(environment)

        context = snapshot(root, environment, tools)

        if not _valid_context(context, tools):
            return None

        normalized = _normalized_environment(
            environment,
            context,
        )

        return _identity({
            "schemaVersion": SCHEMA_VERSION,
            "repository": str(root),
            "runtime": context,
            "pythonPath": python_paths,
            "environment": {
                name: value
                for name, value in normalized.items()
                if name not in SHELL_BOOKKEEPING
            },
        })

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
        TypeError,
    ):
        return None
