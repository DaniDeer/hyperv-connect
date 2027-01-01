"""Conservative input identities for local Go test qualification caching."""

import hashlib
import json
import os
import re
import stat
from collections.abc import Mapping
from dataclasses import asdict
from pathlib import Path, PurePosixPath

from .config import PROFILE_NAME, load_profile

from tools.development_support.evidence import COVERAGE_FILES
from tools.development_support.repository import (
    RepositoryError,
    _file_status,
    _git,
    _identity,
    _records,
    _repository,
    _verify_index_visibility,
)


SCHEMA_VERSION = 2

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


def _external_execution_requested(environment, profile):
    return any(
        bool(value)
        and name.startswith(profile.blocked_environment_prefixes)
        for name, value in environment.items()
    )


def _valid_context(environment, toolchain, profile):
    return (
        _string_mapping(environment)
        and _string_mapping(toolchain)
        and REQUIRED_TOOLCHAIN_IDENTITIES <= toolchain.keys()
        and all(toolchain.values())
        and not _external_execution_requested(environment, profile)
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

    if name.startswith("tools/qualification/"):
        return True

    return name.startswith("tests/infrastructure/")


def _tooling_is_go_independent(names):
    return not any(
        name.endswith(".go")
        and (
            "/" not in name
            or name.startswith("scripts/")
            or name.startswith("tests/infrastructure/")
            or name.startswith("tools/qualification/")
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


def _retained_input(name, profile):
    if any(
        name.startswith(root + "/")
        for root in profile.retained_ignored_roots
    ):
        return True

    for root in profile.distribution_roots:
        if name.startswith(root + "/"):
            relative = name[len(root) + 1:]

            if "dist" in PurePosixPath(relative).parts[1:-1]:
                return True

    return re.fullmatch(
        rf"dist/{re.escape(profile.artifact_prefix)}"
        r"-host-diag-[0-9a-f]{7,40}\.exe",
        name,
    ) is not None


def _generated_output(root, name, profile):
    if _build_input(name):
        return False

    if _trusted_nix_output(root, name):
        return True

    coverage_outputs = {
        f"{profile.coverage_directory}/{report}"
        for report in COVERAGE_FILES
    }

    if not (
        name in coverage_outputs
        or name.startswith("site/")
        or name.startswith(".cache/")
        or re.fullmatch(
            rf"dist/{re.escape(profile.artifact_prefix)}"
            r"-acceptance-[0-9a-f]{7,40}\.tar\.gz",
            name,
        )
    ):
        return False

    return _file_status(root, name) is not None


def _collect_source_identities(root, profile, *, exclude_go_tooling):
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
        if _retained_input(name, profile)
    }

    if any(
        not _generated_output(root, name, profile)
        for name in sorted(ignored - retained)
    ):
        return None

    names = tracked | untracked | retained

    exclude_tooling = (
        exclude_go_tooling
        and _tooling_is_go_independent(names)
    )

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

    return identities


def _source_identities(root, profile):
    identities = _collect_source_identities(
        root,
        profile,
        exclude_go_tooling=True,
    )

    if identities is None:
        return None

    if PROFILE_NAME not in identities:
        return None

    if "go.mod" not in identities:
        return None

    if "scripts/verify-tests.sh" not in identities:
        return None

    return identities


def fingerprint(root, environment, toolchain):
    """Return a cache key or None when inputs cannot be qualified."""
    try:
        root = _repository(root)
        profile = load_profile(root)

        if not _valid_context(environment, toolchain, profile):
            return None

        identities = _source_identities(root, profile)

        if identities is None:
            return None

        inputs = {
            "schemaVersion": SCHEMA_VERSION,
            "repository": str(root),
            "files": identities,
            "profile": asdict(profile),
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


def gate_source_inventory(root):
    """Acquire qualified inputs without Go-specific tooling exclusions."""
    try:
        root = _repository(root)
        profile = load_profile(root)

        return _collect_source_identities(
            root,
            profile,
            exclude_go_tooling=False,
        )

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
    ):
        return None
