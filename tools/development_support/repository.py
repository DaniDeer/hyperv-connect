"""Read-only Git and filesystem primitives."""

import hashlib
import os
import re
import stat
import subprocess
from pathlib import Path

from .contracts import _valid_path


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

def _verify_index_visibility(root):
    payload = _git(root, "ls-files", "-v", "-z").stdout

    for record in _records(payload):
        _require(
            record.startswith(b"H "),
            "Unsupported or hidden Git index entry",
        )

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


def read_committed_file(root, baseline, name, maximum):
    _require(
        isinstance(baseline, str)
        and re.fullmatch(r"[0-9a-f]{40}", baseline) is not None
        and _valid_path(name)
        and type(maximum) is int
        and maximum > 0,
        "Invalid committed file request",
    )

    _require(
        _git(root, "cat-file", "-t", baseline).stdout == b"commit\n",
        "Invalid committed revision",
    )

    records = _records(
        _git(
            root,
            "ls-tree",
            "-z",
            baseline,
            "--",
            name,
        ).stdout
    )

    _require(
        len(records) == 1,
        "Missing committed file",
    )

    metadata, separator, path = records[0].partition(b"\t")

    fields = metadata.split()

    _require(
        bool(separator)
        and path == name.encode("ascii")
        and len(fields) == 3
        and fields[0] in (b"100644", b"100755")
        and fields[1] == b"blob"
        and re.fullmatch(
            rb"[0-9a-f]{40}",
            fields[2],
        ) is not None,
        "Invalid committed file file",
    )

    blob = fields[2].decode("ascii")

    size = int(
        _git(root, "cat-file", "-s", blob).stdout
    )

    _require(
        0 < size <= maximum,
        "Invalid committed file size",
    )

    content = _git(
        root,
        "cat-file",
        "blob",
        blob,
    ).stdout

    _require(
        len(content) == size,
        "Baseline qualification profile size mismatch",
    )
    return content
