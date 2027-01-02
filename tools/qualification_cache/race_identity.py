"""Independent Go race package cache identities."""

import hashlib
import json
import re
import subprocess
import tempfile
from pathlib import Path

from tools.development_support.repository import _repository

from .gate_inputs import GateInputScope, _digest, fingerprint_gate


SCHEMA_VERSION = 1

RACE_ARGUMENTS = (
    "-mod=readonly",
    "-race",
    "-count=3",
    "-timeout=180s",
    "-v",
)


def _valid_package(package):
    return (
        isinstance(package, str)
        and 1 <= len(package) <= 512
        and "/" in package
        and all(
            re.fullmatch(
                r"[A-Za-z0-9][A-Za-z0-9._~+-]*",
                part,
            ) is not None
            for part in package.split("/")
        )
    )


def fingerprint_package(
    scope, inventory, runtime_identity, package, binary_identity
):
    """Bind one race test result to its inputs and executable."""
    if (
        not isinstance(scope, GateInputScope)
        or scope.gate_id != "tests"
        or scope.script != "scripts/verify-tests.sh"
        or not _valid_package(package)
        or not _digest(binary_identity)
    ):
        return None

    inputs = fingerprint_gate(
        scope,
        inventory,
        runtime_identity,
    )

    if inputs is None:
        return None

    payload = {
        "schemaVersion": SCHEMA_VERSION,
        "package": package,
        "binary": binary_identity,
        "inputs": inputs,
        "arguments": RACE_ARGUMENTS,
    }

    return hashlib.sha256(
        json.dumps(
            payload,
            sort_keys=True,
            separators=(",", ":"),
            ensure_ascii=True,
        ).encode("utf-8")
    ).hexdigest()


def acquire_binary_identity(root, package):
    """Compile and identify a race test binary without executing tests."""
    if not _valid_package(package):
        return None

    try:
        root = _repository(root)

        with tempfile.TemporaryDirectory(
            prefix="qualification-race-binary-"
        ) as directory:
            binary = Path(directory) / "package.test"

            result = subprocess.run(
                [
                    "go", "test",
                    "-mod=readonly",
                    "-race",
                    "-c",
                    "-o", str(binary),
                    package,
                ],
                cwd=root,
                capture_output=True,
                timeout=210,
                check=False,
            )

            if result.returncode or not binary.is_file():
                return None

            with binary.open("rb") as stream:
                return hashlib.file_digest(
                    stream, "sha256"
                ).hexdigest()

    except (OSError, ValueError, subprocess.TimeoutExpired):
        return None
