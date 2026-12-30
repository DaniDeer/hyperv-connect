"""Conservative input identities for local Go test qualification caching."""

import hashlib
import json
import os
import re
import stat
from collections.abc import Mapping
from pathlib import Path, PurePosixPath

from tools.development_support.repository import (
    RepositoryError,
    _file_status,
    _git,
    _identity,
    _records,
    _repository,
    _verify_index_visibility,
)


SCHEMA_VERSION = 1

SHELL_BOOKKEEPING = frozenset({
    "PWD",
    "OLDPWD",
    "SHLVL",
    "_",
})

REQUIRED_TOOLCHAIN_IDENTITIES = frozenset({
    "go",
    "platform",
    "compiler",
})

COVERAGE_OUTPUTS = frozenset({
    "dist/coverage/coverage.out",
    "dist/coverage/summary.txt",
    "dist/coverage/index.html",
})

BUILD_INPUT_SUFFIXES = frozenset({
    ".go", ".c", ".h", ".cc", ".cpp", ".cxx",
    ".hpp", ".s", ".syso", ".swig", ".swigcxx",
})

MODULE_FILENAMES = frozenset({
    "go.mod", "go.sum", "go.work", "go.work.sum",
})


def _string_mapping(value):
    return (
        isinstance(value, Mapping)
        and all(
            isinstance(key, str)
            and bool(key)
            and isinstance(item, str)
            for key, item in value.items()
        )
    )


def _external_execution_requested(environment):
    return any(
        bool(value)
        and (
            name.startswith("HVC_")
            or name.startswith("HVCONNECT_TEST_")
        )
        for name, value in environment.items()
    )


def _valid_context(environment, toolchain):
    return (
        _string_mapping(environment)
        and _string_mapping(toolchain)
        and REQUIRED_TOOLCHAIN_IDENTITIES <= toolchain.keys()
        and all(toolchain.values())
        and not _external_execution_requested(environment)
    )


def _names(root, *arguments):
    return {
        os.fsdecode(record)
        for record in _records(
            _git(root, "ls-files", "-z", *arguments).stdout
        )
    }


def _build_input(name):
    path = PurePosixPath(name)

    return (
        path.name.lower() in MODULE_FILENAMES
        or path.suffix.lower() in BUILD_INPUT_SUFFIXES
    )


def _python_tooling(name):
    if not name.endswith(".py"):
        return False

    if name.startswith("scripts/qualification/"):
        # Cache implementation changes must invalidate old results.
        return not PurePosixPath(name).name.startswith("cache")

    return name.startswith("tests/infrastructure/")


def _tooling_is_go_independent(names):
    return not any(
        name.endswith(".go")
        and (
            "/" not in name
            or name.startswith("scripts/")
            or name.startswith("tests/infrastructure/")
        )
        for name in names
    )


def _trusted_nix_output(root, name):
    if not (
        name == ".devcontainer/.toolchain"
        or re.fullmatch(r"result(?:-[A-Za-z0-9._-]+)?", name)
    ):
        return False

    path = root / name

    if name == ".devcontainer/.toolchain":
        if not stat.S_ISDIR(path.parent.lstat().st_mode):
            return False

    if not stat.S_ISLNK(path.lstat().st_mode):
        return False

    target = os.readlink(path)

    return re.fullmatch(
        r"/nix/store/[0-9a-z]{32}-[A-Za-z0-9+._?=-]+",
        target,
    ) is not None


def _retained_input(name):
    return (
        name.startswith("experiments/controlled-connectivity/")
        or (
            name.startswith("experiments/")
            and "dist" in PurePosixPath(name).parts[2:-1]
        )
        or re.fullmatch(
            r"dist/hyperv-connect-host-diag-[0-9a-f]{7,40}\.exe",
            name,
        ) is not None
    )


def _generated_output(root, name):
    if _build_input(name):
        return False

    if _trusted_nix_output(root, name):
        return True

    if not (
        name in COVERAGE_OUTPUTS
        or name.startswith("site/")
        or name.startswith(".cache/")
        or re.fullmatch(
            r"dist/hyperv-connect-acceptance-[0-9a-f]{7,40}\.tar\.gz",
            name,
        )
    ):
        return False

    return _file_status(root, name) is not None


def _source_identities(root):
    _verify_index_visibility(root)

    tracked = _names(root, "--cached")

    untracked = _names(
        root,
        "--others",
        "--exclude-standard",
    )

    ignored = _names(
        root,
        "--others",
        "--ignored",
        "--exclude-standard",
    )

    retained = {
        name for name in ignored
        if _retained_input(name)
    }

    if any(
        not _generated_output(root, name)
        for name in sorted(ignored - retained)
    ):
        return None

    names = tracked | untracked | retained

    exclude_tooling = _tooling_is_go_independent(names)

    identities = {}

    for name in sorted(names):
        metadata = _file_status(root, name)

        if metadata is None:
            if name in untracked or name in retained:
                return None

            # Removed tracked files change the input inventory.
            continue

        if (
            exclude_tooling
            and _python_tooling(name)
        ):
            continue

        identities[name] = {
            "mode": stat.S_IMODE(metadata.st_mode),
            "sha256": _identity(root, name),
        }

    if "go.mod" not in identities:
        return None

    if "scripts/verify-tests.sh" not in identities:
        return None

    return identities


def fingerprint(root, environment, toolchain):
    """Return a cache key or None when inputs cannot be qualified."""
    if not _valid_context(environment, toolchain):
        return None

    try:
        root = _repository(root)

        identities = _source_identities(root)

        if identities is None:
            return None

        inputs = {
            "schemaVersion": SCHEMA_VERSION,
            "repository": str(root),
            "files": identities,
            "environment": {
                name: value
                for name, value in environment.items()
                if name not in SHELL_BOOKKEEPING
            },
            "toolchain": dict(toolchain),
        }

        encoded = json.dumps(
            inputs,
            sort_keys=True,
            separators=(",", ":"),
            ensure_ascii=True,
            allow_nan=False,
        ).encode("utf-8")

        return hashlib.sha256(encoded).hexdigest()

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
    ):
        return None
