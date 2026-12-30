"""Read-only development milestone repository guards."""

import hashlib
import os
import re
import stat
from collections.abc import Mapping
from pathlib import Path

from .contract import _valid_path
from tools.development_support.repository import (
    RepositoryError,
    _require,
    _git,
    _repository,
    _records,
    _verify_index_visibility,
    _file_status,
    _identity,
)


DELETED_IDENTITY_PREFIX = "deleted:"


def _baseline_tree(root, revision="HEAD"):
    entries = {}

    payload = _git(root, "ls-tree", "-r", "-z", revision).stdout

    for record in _records(payload):
        metadata, separator, path = record.partition(b"\t")

        _require(bool(separator), "Invalid repository tree record")

        fields = metadata.split()

        _require(len(fields) == 3, "Invalid repository tree metadata")

        entries[os.fsdecode(path)] = fields[0]

    return entries


def _status(root):
    payload = _git(
        root,
        "status",
        "--porcelain=v1",
        "-z",
        "--untracked-files=all",
        "--no-renames",
        "--ignore-submodules=none",
    ).stdout

    changes = {}

    for record in _records(payload):
        _require(
            len(record) >= 4 and record[2:3] == b" ",
            "Invalid repository status record",
        )

        status = record[:2]
        path = os.fsdecode(record[3:])

        _require(path not in changes, "Duplicate repository status path")

        changes[path] = status

    return changes


def _ignored(root, path):
    return _git(
        root,
        "check-ignore",
        "-q",
        "--",
        path,
        allowed=(0, 1),
    ).returncode == 0


def _declarations(manifest):
    _require(isinstance(manifest, Mapping), "Invalid milestone manifest")

    revision = manifest.get("baseline")

    _require(
        isinstance(revision, str)
        and re.fullmatch(r"[0-9a-f]{40}", revision) is not None,
        "Invalid declared baseline revision",
    )

    files = manifest.get("files")

    _require(
        isinstance(files, list) and bool(files),
        "Missing file declarations",
    )

    entries = {}

    for entry in files:
        _require(
            isinstance(entry, Mapping)
            and set(entry) == {"path", "operation", "role"},
            "Invalid repository file declaration",
        )

        path = entry["path"]
        operation = entry["operation"]
        role = entry["role"]

        _require(_valid_path(path), "Invalid declared repository path")

        _require(
            operation in ("add", "modify", "delete"),
            "Unsupported declared file operation",
        )

        _require(
            role in ("implementation", "regression", "boundary", "documentation"),
            "Unsupported declared file role",
        )

        _require(
            operation != "delete"
            or role in ("implementation", "documentation"),
            "Cannot delete qualification regression files",
        )

        _require(
            path not in entries,
            "Duplicate repository file declaration",
        )

        entries[path] = entry

    return revision, entries


def _inspect(root, manifest):
    root = _repository(root)

    revision, entries = _declarations(manifest)

    head = _git(root, "rev-parse", "HEAD").stdout.decode("ascii").strip()

    _require(head == revision, "Repository baseline revision mismatch")

    _verify_index_visibility(root)

    return root, entries, _baseline_tree(root)


def _verify_declared_files(root, entries, tree, selected):
    for path, entry in entries.items():
        metadata = _file_status(root, path)

        if entry["operation"] == "add":
            _require(path not in tree, "Addition already exists in baseline")
            _require(not _ignored(root, path), "Declared addition is ignored")

            _require(
                (metadata is not None) == (path in selected),
                "Unexpected addition presence",
            )

        else:
            mode = tree.get(path)

            _require(
                mode in (b"100644", b"100755"),
                "Change lacks regular baseline file",
            )

            if entry["operation"] == "delete" and path in selected:
                _require(
                    metadata is None,
                    "Declared deletion is still present",
                )
                continue

            _require(
                metadata is not None,
                "Declared baseline file is missing",
            )

            executable = bool(metadata.st_mode & stat.S_IXUSR)

            _require(
                executable == (mode == b"100755"),
                "Unauthorized executable permission change",
            )


def verify_baseline(root, manifest):
    """Verify the clean declared development baseline."""
    root, entries, tree = _inspect(root, manifest)

    _require(not _status(root), "Development baseline is not clean")

    _verify_declared_files(root, entries, tree, set())


def verify_scope(root, manifest, roles):
    """Verify the exact phase-specific repository change scope."""
    root, entries, tree = _inspect(root, manifest)

    available_roles = {entry["role"] for entry in entries.values()}

    _require(
        isinstance(roles, (set, frozenset))
        and bool(roles)
        and roles <= available_roles,
        "Invalid qualification phase roles",
    )

    selected = {
        path
        for path, entry in entries.items()
        if entry["role"] in roles
    }

    statuses = {
        "add": b"??",
        "modify": b" M",
        "delete": b" D",
    }

    expected = {
        path: statuses[entries[path]["operation"]]
        for path in selected
    }

    _require(
        _status(root) == expected,
        "Repository changes differ from declared phase scope",
    )

    _verify_declared_files(root, entries, tree, selected)


def record_identities(root, paths):
    """Record SHA-256 identities for declared repository files."""
    root = _repository(root)

    _require(
        isinstance(paths, (tuple, list))
        and 1 <= len(paths) <= 256,
        "Invalid identity file selection",
    )

    identities = {}

    for path in paths:
        _require(_valid_path(path), "Invalid identity file path")
        _require(path not in identities, "Duplicate identity file path")

        identities[path] = _identity(root, path)

    return identities


def verify_identities(root, identities):
    """Verify previously recorded repository file identities."""
    _require(
        isinstance(identities, Mapping)
        and 1 <= len(identities) <= 256,
        "Invalid identity records",
    )

    for path, digest in identities.items():
        _require(_valid_path(path), "Invalid identity record path")

        _require(
            isinstance(digest, str)
            and re.fullmatch(r"[0-9a-f]{64}", digest) is not None,
            "Invalid SHA-256 identity",
        )

    observed = record_identities(root, list(identities))

    _require(observed == identities, "Protected file identity changed")


def record_change_identities(root, manifest, paths):
    """Record identities for declared file operations."""
    root, entries, tree = _inspect(root, manifest)

    _require(
        isinstance(paths, (tuple, list))
        and 1 <= len(paths) <= 256,
        "Invalid change identity selection",
    )

    identities = {}

    for path in paths:
        _require(
            _valid_path(path)
            and path in entries
            and path not in identities,
            "Invalid declared change identity path",
        )

        entry = entries[path]

        if entry["operation"] != "delete":
            identities[path] = _identity(root, path)
            continue

        _require(
            tree.get(path) in (b"100644", b"100755"),
            "Deletion lacks regular baseline file",
        )

        _require(
            _file_status(root, path) is None,
            "Declared deletion is still present",
        )

        original = _git(
            root,
            "cat-file",
            "blob",
            f"{manifest['baseline']}:{path}",
        ).stdout

        digest = hashlib.sha256(original).hexdigest()

        identities[path] = DELETED_IDENTITY_PREFIX + digest

    return identities


def verify_change_identities(root, manifest, identities):
    """Verify declared operations against qualified identities."""
    _require(
        isinstance(identities, Mapping)
        and 1 <= len(identities) <= 256,
        "Invalid change identity records",
    )

    observed = record_change_identities(
        root,
        manifest,
        list(identities),
    )

    _require(
        observed == identities,
        "Protected change identity changed",
    )
