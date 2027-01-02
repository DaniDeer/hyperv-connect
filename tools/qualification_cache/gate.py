"""Canonical local Go test cache gate integration."""

import argparse
import hashlib
import sys
import tempfile
import time
from pathlib import Path

from .execution import (
    TestGateResult,
    _execute_canonical,
    _execute_script,
    run_test_gate,
)

from .runtime import runtime_fingerprint
from .storage import _digest, _valid_log

from tools.development_support.evidence import (
    CACHED_TEST_START,
    EvidenceError,
    MAX_LOG_BYTES,
    _read_evidence,
)

from tools.development_support.repository import RepositoryError, _repository


def emit_result(result, log, duration, stream, *, replay=True):
    """Emit canonical executed or cached gate evidence."""
    if (
        not isinstance(result, TestGateResult)
        or type(result.exit_code) is not int
        or type(duration) is not int
        or duration < 0
        or not isinstance(log, str)
    ):
        raise ValueError("Invalid test gate result")

    if result.status == "cached":
        if (
            result.exit_code != 0
            or not _digest(result.key)
            or not _valid_log(log)
            or not replay
        ):
            raise ValueError("Invalid cached test result")

        digest = hashlib.sha256(
            log.encode("utf-8")
        ).hexdigest()

        stream.write(
            CACHED_TEST_START + "\n"
            + log + "\n"
            + "CACHED: verify-tests.sh "
            + f"(input={result.key} log={digest})\n"
        )

        return 0

    if result.status != "executed":
        raise ValueError("Unknown test gate status")

    if result.exit_code == 0 and not _valid_log(log):
        raise ValueError("Incomplete successful test evidence")

    if replay:
        stream.write(log)

    if log and not log.endswith("\n"):
        stream.write("\n")

    if result.exit_code != 0:
        if result.exit_code < 0:
            return min(255, 128 - result.exit_code)

        return min(255, result.exit_code)

    stream.write(f"PASS: verify-tests.sh ({duration}s)\n")

    return 0


def _execute_live(root, log_path):
    print("CACHE MISS: verify-tests.sh", flush=True)

    local_script = "tools/qualification_cache/verify-tests.sh"

    if (root / local_script).is_file():
        return _execute_script(
            root,
            local_script,
            log_path,
            output=sys.stdout.buffer,
        )

    return _execute_canonical(
        root,
        log_path,
        output=sys.stdout.buffer,
    )


def _require_hit(_root, _log_path):
    raise ValueError("No matching qualified cached test result")


def main():
    parser = argparse.ArgumentParser(
        description="Local canonical Go test cache gate",
    )

    parser.add_argument(
        "mode",
        nargs="?",
        choices=("require-hit",),
    )

    arguments = parser.parse_args()

    started = time.monotonic()

    try:
        root = _repository(Path.cwd())

        with tempfile.TemporaryDirectory(
            prefix="hvc-test-gate-"
        ) as directory:
            log_path = Path(directory) / "tests.log"

            result = run_test_gate(
                root,
                log_path,
                acquire=runtime_fingerprint,
                execute=(
                    _require_hit
                    if arguments.mode == "require-hit"
                    else _execute_live
                ),
            )

            log = _read_evidence(
                log_path,
                MAX_LOG_BYTES,
            )

            duration = int(time.monotonic() - started)

            if result.status == "executed" and result.exit_code == 0:
                if result.cache_saved:
                    print("CACHE STORED: verify-tests.sh")
                else:
                    print("CACHE BYPASS: verify-tests.sh")

            return emit_result(
                result,
                log,
                duration,
                sys.stdout,
                replay=result.status == "cached",
            )

    except KeyboardInterrupt:
        return 130

    except (
        EvidenceError,
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
    ) as error:
        print(
            f"FAIL: Local cached test gate: {error}",
            file=sys.stderr,
        )

        return 1


if __name__ == "__main__":
    sys.exit(main())
