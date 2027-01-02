"""Locally reuse independently qualified native race test packages."""

import re
import subprocess
import sys
import tempfile

from tools.development_support.evidence import (
    EvidenceError,
    MAX_LOG_BYTES,
)
from tools.development_support.repository import _repository
from tools.development_support.race_receipt import encode_race_receipt
from tools.development_support.race_evidence import (
    validate_race_package_log,
)

from .race_identity import RACE_ARGUMENTS
from .race_keys import acquire_package_keys
from .race_storage import load_package_success, store_package_success


def split_package_logs(log, packages):
    """Split successful native Go package-list output."""
    if not isinstance(log, str):
        return None

    expected = set(packages)
    completed = set()
    logs = {}
    pending = []

    for line in log.splitlines(keepends=True):
        pending.append(line)

        result = re.fullmatch(
            r"(ok|[?])[ \t]+(\S+)[ \t]+"
            r"(\d+(?:\.\d+)?s|\[no test files\])",
            line.rstrip("\r\n"),
        )

        if result is None:
            continue

        status, package, duration = result.groups()

        if package not in expected or package in completed:
            return None

        if (
            status == "ok"
            and duration != "[no test files]"
        ):
            logs[package] = "".join(pending)

        elif (
            status != "?"
            or duration != "[no test files]"
        ):
            return None

        completed.add(package)
        pending = []

    if completed != expected or "".join(pending).strip():
        return None

    return logs


def _package_list(root):
    try:
        result = subprocess.run(
            ["go", "list", "-mod=readonly", "./..."],
            cwd=root,
            capture_output=True,
            check=True,
            timeout=60,
        )

        packages = tuple(result.stdout.decode("utf-8").splitlines())

        if (
            not packages
            or len(set(packages)) != len(packages)
            or not all(
                re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._~+/-]*", item)
                for item in packages
            )
        ):
            return None

        return packages

    except (OSError, ValueError, subprocess.SubprocessError):
        return None


def _run_native(root, packages, output):
    """Preserve native verbose execution and live output."""
    with tempfile.TemporaryFile() as log:
        with subprocess.Popen(
            ["go", "test", *RACE_ARGUMENTS, *packages],
            cwd=root,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        ) as process:
            for block in iter(
                lambda: process.stdout.read1(65536), b""
            ):
                log.write(block)
                output.write(block)
                output.flush()

            status = process.wait()

        log.seek(0)
        raw = log.read(MAX_LOG_BYTES + 1)

    if len(raw) > MAX_LOG_BYTES:
        return status, None

    try:
        return status, raw.decode("utf-8")
    except UnicodeError:
        return status, None


def _convert_package(root, package, log):
    try:
        result = subprocess.run(
            ["go", "tool", "test2json", "-p", package],
            cwd=root,
            input=log.encode("utf-8"),
            capture_output=True,
            check=True,
            timeout=60,
        )

        evidence = result.stdout.decode("utf-8")

        if validate_race_package_log(package, evidence):
            return evidence

    except (OSError, ValueError, subprocess.SubprocessError):
        pass

    return None


def _write(output, message):
    output.write((message + "\n").encode("utf-8"))
    output.flush()


def run_race(root, output):
    """Execute every missed package, reusing only verified successes."""
    root = _repository(root)
    keys = acquire_package_keys(root)

    if not keys:
        return _run_native(root, ("./...",), output)[0]

    packages = _package_list(root)

    if not packages:
        return _run_native(root, ("./...",), output)[0]

    hits = {}

    for package in packages:
        key = keys.get(package)

        if key is None:
            continue

        record = load_package_success(root, package, key)

        if record is None:
            continue

        try:
            hits[package] = encode_race_receipt(
                package, key, record.log
            )
        except EvidenceError:
            continue

    misses = tuple(
        package for package in packages
        if package not in hits
    )

    status, log = 0, ""

    if misses:
        status, log = _run_native(
            root,
            misses if hits else ("./...",),
            output,
        )

    if status != 0:
        return status

    current = acquire_package_keys(root)

    if any(current.get(package) != keys[package] for package in hits):
        _write(output, "FAIL: Cached race package identity changed")
        return 1

    for package, receipt in hits.items():
        _write(output, receipt)
        _write(output, f"RACE CACHE HIT: {package}")

    logs = split_package_logs(log, misses)

    if logs is not None:
        for package, key in keys.items():
            if (
                package in hits
                or package not in logs
                or current.get(package) != key
            ):
                continue

            evidence = _convert_package(
                root, package, logs[package]
            )

            if evidence is not None and store_package_success(
                root, package, key, evidence, status
            ):
                _write(output, f"RACE CACHE STORED: {package}")

    return 0


if __name__ == "__main__":
    sys.exit(run_race(".", sys.stdout.buffer))
