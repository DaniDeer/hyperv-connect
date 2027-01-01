"""Canonical integration of generic local gate caching."""

import argparse
import sys
import tempfile
import time
from pathlib import Path

from tools.development_support.evidence import (
    EvidenceError,
    MAX_GENERIC_LOG_BYTES,
    _read_evidence,
    encode_generic_gate_receipt,
)
from tools.development_support.repository import _repository

from .gate_execution import run_gate


def execute_gate(root, gate, script, stream, output):
    """Render a fresh result or a verified canonical cache receipt."""
    started = time.monotonic()
    name = f"verify-{gate}.sh"

    with tempfile.TemporaryDirectory(
        prefix="qualification-gate-"
    ) as directory:
        log_path = Path(directory) / "gate.log"

        result = run_gate(
            root,
            gate,
            script,
            log_path,
            output=output,
        )

        if result.status == "cached":
            if result.exit_code != 0:
                raise ValueError("Invalid cached gate exit status")

            if result.cache_saved:
                raise ValueError("Invalid cached gate status")

            try:
                log = _read_evidence(
                    log_path,
                    MAX_GENERIC_LOG_BYTES,
                )

                receipt = encode_generic_gate_receipt(
                    gate, result.key, log
                )

            except (EvidenceError, OSError, UnicodeError):
                stream.write(
                    f"CACHE BYPASS: {name} "
                    "(unusable cached evidence)\n"
                )
                stream.flush()

                result = run_gate(
                    root,
                    gate,
                    script,
                    Path(directory) / "fresh.log",
                    fresh=True,
                    output=output,
                )

            else:
                stream.write(receipt)
                stream.flush()
                return 0

        if (
            result.status != "executed"
            or type(result.exit_code) is not int
            or not -255 <= result.exit_code <= 255
        ):
            raise ValueError("Invalid generic gate result")

        if result.exit_code != 0:
            if result.exit_code < 0:
                return min(255, 128 - result.exit_code)

            return result.exit_code

        cache_status = (
            "STORED" if result.cache_saved else "BYPASS"
        )

        duration = int(time.monotonic() - started)

        stream.write(
            f"\nCACHE {cache_status}: {name}\n"
            f"PASS: {name} ({duration}s)\n"
        )
        stream.flush()

        return 0


def main():
    parser = argparse.ArgumentParser(
        description="Local cached quality gate",
    )

    parser.add_argument("gate")
    parser.add_argument("script")

    arguments = parser.parse_args()

    try:
        root = _repository(Path.cwd())

        return execute_gate(
            root,
            arguments.gate,
            arguments.script,
            sys.stdout,
            sys.stdout.buffer,
        )

    except KeyboardInterrupt:
        return 130

    except (
        EvidenceError,
        OSError,
        UnicodeError,
        ValueError,
    ) as error:
        print(
            f"FAIL: Generic cached quality gate: {error}",
            file=sys.stderr,
        )
        return 1


if __name__ == "__main__":
    sys.exit(main())
