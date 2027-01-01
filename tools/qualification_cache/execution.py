"""Local cached execution of the canonical Go test quality gate."""

import os
import subprocess
from dataclasses import dataclass
from pathlib import Path

from .storage import (
    _digest,
    invalidate_success,
    load_success,
    store_success,
)

from tools.development_support.evidence import (
    EvidenceError,
    MAX_LOG_BYTES,
    _read_evidence,
)

from tools.development_support.repository import (
    RepositoryError,
    _repository,
)


@dataclass(frozen=True)
class TestGateResult:
    exit_code: int
    status: str
    key: str | None
    cache_saved: bool


def _acquire_key(root, acquire):
    if acquire is None:
        return None

    try:
        key = acquire(root)

        return key if _digest(key) else None

    except (
        RepositoryError,
        OSError,
        ValueError,
    ):
        return None


def _execute_canonical(root, log_path, output=None):
    return _execute_script(
        root, "scripts/verify-tests.sh", log_path, output
    )


def _execute_script(root, script, log_path, output=None):
    with log_path.open("xb") as stream:
        with subprocess.Popen(
            [str(root / script)],
            cwd=root,
            stdout=subprocess.PIPE if output is not None else stream,
            stderr=subprocess.STDOUT,
        ) as process:
            if output is not None:
                for block in iter(
                    lambda: process.stdout.read1(65536),
                    b"",
                ):
                    stream.write(block)
                    stream.flush()

                    output.write(block)
                    output.flush()

            return process.wait()

def _write_cached_log(log_path, result):
    with log_path.open("x", encoding="utf-8", newline="") as stream:
        stream.write(result.log)


def _store_execution(root, log_path, key, acquire):
    if key is None:
        return False

    if _acquire_key(root, acquire) != key:
        return False

    try:
        log = _read_evidence(log_path, MAX_LOG_BYTES)

    except (
        EvidenceError,
        OSError,
        UnicodeError,
    ):
        return False

    return store_success(root, key, log, 0)


def run_test_gate(
    root,
    log_path,
    *,
    acquire=None,
    execute=None,
    fresh=False,
):
    """Execute or reuse independently qualified Go test evidence."""
    root = _repository(root)
    log_path = Path(log_path)

    if os.path.lexists(log_path):
        raise ValueError("Execution log already exists")

    key = _acquire_key(root, acquire)

    if key is not None and not fresh:
        cached = load_success(root, key)

        if cached is not None:
            current_key = _acquire_key(root, acquire)

            if (
                current_key == key
                and load_success(root, key) == cached
            ):
                _write_cached_log(log_path, cached)

                return TestGateResult(
                    exit_code=0,
                    status="cached",
                    key=key,
                    cache_saved=False,
                )

            key = current_key

    if execute is None:
        execute = _execute_canonical

    try:
        exit_code = execute(root, log_path)

    except (KeyboardInterrupt, OSError):
        if key is not None:
            invalidate_success(root, key)

        raise

    if (
        type(exit_code) is not int
        or not -255 <= exit_code <= 255
    ):
        if key is not None:
            invalidate_success(root, key)

        raise ValueError("Invalid test execution exit status")

    if exit_code != 0:
        if key is not None:
            invalidate_success(root, key)

        return TestGateResult(
            exit_code=exit_code,
            status="executed",
            key=key,
            cache_saved=False,
        )

    saved = _store_execution(
        root,
        log_path,
        key,
        acquire,
    )

    return TestGateResult(
        exit_code=0,
        status="executed",
        key=key,
        cache_saved=saved,
    )
