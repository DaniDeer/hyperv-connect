"""Bounded acquisition of declarative quality gate manifests."""

import os
import stat
from pathlib import Path

from .contract import (
    GateManifestError,
    MAX_MANIFEST_BYTES,
    decode_manifest,
)


MANIFEST_NAME = "quality-gates.toml"


def _file_identity(metadata):
    return (
        metadata.st_dev,
        metadata.st_ino,
        metadata.st_mode,
        metadata.st_nlink,
        metadata.st_size,
        metadata.st_mtime_ns,
        metadata.st_ctime_ns,
    )


def _read_manifest(descriptor):
    before = os.fstat(descriptor)

    if (
        not stat.S_ISREG(before.st_mode)
        or before.st_nlink != 1
        or not 0 < before.st_size <= MAX_MANIFEST_BYTES
    ):
        raise GateManifestError(
            "Invalid quality gate manifest file",
        )

    chunks = []
    remaining = MAX_MANIFEST_BYTES + 1

    while remaining:
        chunk = os.read(descriptor, remaining)

        if not chunk:
            break

        chunks.append(chunk)
        remaining -= len(chunk)

    content = b"".join(chunks)

    after = os.fstat(descriptor)

    if (
        _file_identity(before) != _file_identity(after)
        or len(content) != before.st_size
    ):
        raise GateManifestError(
            "Quality gate manifest changed during acquisition",
        )

    return content


def load_manifest(root):
    """Acquire a manifest from an explicitly trusted repository root."""
    if (
        not isinstance(root, (str, os.PathLike))
        or root == ""
    ):
        raise GateManifestError(
            "Invalid quality gate repository root",
        )

    try:
        path = Path(root) / MANIFEST_NAME

    except (TypeError, ValueError) as error:
        raise GateManifestError(
            "Invalid quality gate repository root",
        ) from error

    try:
        descriptor = os.open(
            path,
            os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
        )

        try:
            content = _read_manifest(descriptor)

        finally:
            os.close(descriptor)

    except (OSError, ValueError) as error:
        if isinstance(error, GateManifestError):
            raise

        raise GateManifestError(
            "Cannot acquire quality gate manifest",
        ) from error

    return decode_manifest(content)


def load_baseline_manifest(root, baseline):
    """Acquire the manifest of the current committed baseline."""
    from tools.development_support.repository import (
        RepositoryError,
        _git,
        _repository,
        read_committed_file,
    )

    try:
        root = _repository(root)

        if (
            _git(root, "rev-parse", "HEAD").stdout.decode().strip()
            != baseline
        ):
            raise GateManifestError("Gate baseline differs from HEAD")

        content = read_committed_file(
            root, baseline, MANIFEST_NAME, MAX_MANIFEST_BYTES
        )

        return decode_manifest(content)

    except (RepositoryError, OSError, UnicodeError) as error:
        raise GateManifestError(
            "Cannot acquire committed gate manifest"
        ) from error
