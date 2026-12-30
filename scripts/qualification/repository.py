"""Read-only development milestone repository guards."""

import hashlib
import os
import re
import stat
import subprocess
from collections.abc import Mapping
from pathlib import Path

from contract import _valid_path


class RepositoryError(ValueError):
    """Repository qualification contract violation."""


def _require(condition, message):
    if not condition:
        raise RepositoryError(message)


def _git(root, *arguments, allowed=(0,)):
    environment = {
        key: value
        for key, value in os.environ.items()
        if not key.startswith("GIT_")
    }

    environment["GIT_OPTIONAL_LOCKS"] = "0"
    environment["GIT_TERMINAL_PROMPT"] = "0"

    try:
        result = subprocess.run(
            [
                "git",
                "-c", "core.fsmonitor=false",
                "-c", "core.untrackedCache=false",
                "-c", "core.fileMode=true",
                *arguments,
            ],
            cwd=root,
            env=environment,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )

    except OSError as error:
        raise RepositoryError("Cannot execute repository inspection") from error

    _require(
        result.returncode in allowed,
        f"Repository inspection failed: {arguments[0]}",
    )

    return result


def _repository(root):
    try:
        root = Path(root).resolve(strict=True)

        reported = Path(
            os.fsdecode(
                _git(root, "rev-parse", "--show-toplevel").stdout
            ).rstrip("\n")
        ).resolve(strict=True)

    except (OSError, RuntimeError) as error:
        raise RepositoryError("Invalid repository directory") from error

    _require(root == reported, "Expected repository root")

    return root


def _records(payload):
    if not payload:
        return []

    _require(payload.endswith(b"\0"), "Invalid repository record stream")

    return payload[:-1].split(b"\0")


def _baseline_tree(root):
    entries = {}

    payload = _git(root, "ls-tree", "-r", "-z", "HEAD").stdout

    for record in _records(payload):
        metadata, separator, path = record.partition(b"\t")

        _require(bool(separator), "Invalid repository tree record")

        fields = metadata.split()

        _require(len(fields) == 3, "Invalid repository tree metadata")

        entries[os.fsdecode(path)] = fields[0]

    return entries


def _verify_index_visibility(root):
    payload = _git(root, "ls-files", "-v", "-z").stdout

    for record in _records(payload):
        _require(
            record.startswith(b"H "),
            "Unsupported or hidden Git index entry",
        )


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


def _file_status(root, name):
    _require(_valid_path(name), "Invalid repository file path")

    current = root
    components = name.split("/")

    for index, component in enumerate(components):
        current = current / component

        try:
            metadata = current.lstat()

        except FileNotFoundError:
            return None

        except OSError as error:
            raise RepositoryError(
                "Cannot inspect repository file"
            ) from error

        if index < len(components) - 1:
            _require(
                stat.S_ISDIR(metadata.st_mode),
                "Unsafe repository parent directory",
            )
        else:
            _require(
                stat.S_ISREG(metadata.st_mode),
                "Expected regular repository file",
            )

    return metadata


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
            operation in ("add", "modify"),
            "Unsupported declared file operation",
        )

        _require(
            role in ("implementation", "regression", "boundary", "documentation"),
            "Unsupported declared file role",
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
                "Modification lacks regular baseline file",
            )

            _require(
                metadata is not None,
                "Declared modification is missing",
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

    expected = {
        path: b"??" if entries[path]["operation"] == "add" else b" M"
        for path in selected
    }

    _require(
        _status(root) == expected,
        "Repository changes differ from declared phase scope",
    )

    _verify_declared_files(root, entries, tree, selected)


def _identity(root, path):
    _require(
        _file_status(root, path) is not None,
        "Identity file is missing",
    )

    digest = hashlib.sha256()

    try:
        descriptor = os.open(
            root / path,
            os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
        )

        with os.fdopen(descriptor, "rb") as stream:
            _require(
                stat.S_ISREG(os.fstat(stream.fileno()).st_mode),
                "Identity file is not regular",
            )

            for block in iter(lambda: stream.read(65536), b""):
                digest.update(block)

    except OSError as error:
        raise RepositoryError("Cannot acquire file identity") from error

    return digest.hexdigest()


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
