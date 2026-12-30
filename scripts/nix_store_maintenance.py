"""Targeted maintenance of unreferenced repository snapshots."""

import argparse
import os
import re
import stat
import subprocess
import sys
import tempfile
from pathlib import Path


MODULE = b"module github.com/DaniDeer/hyperv-connect"
STORE_ROOT = Path("/nix/store")
MAX_MODULE_BYTES = 65536

SNAPSHOT_NAME = re.compile(
    r"[0123456789abcdfghijklmnpqrsvwxyz]{32}-source"
)


class MaintenanceError(RuntimeError):
    """Nix store maintenance failure."""


def _repository_snapshot(path):
    try:
        if not stat.S_ISDIR(path.lstat().st_mode):
            return False

        module = path / "go.mod"

        if not stat.S_ISREG(module.lstat().st_mode):
            return False

        descriptor = os.open(
            module,
            os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
        )

        with os.fdopen(descriptor, "rb") as stream:
            if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
                return False

            payload = stream.read(MAX_MODULE_BYTES + 1)

        if len(payload) > MAX_MODULE_BYTES:
            return False

        declarations = [
            line
            for line in payload.splitlines()
            if line.startswith(b"module ")
        ]

        return declarations == [MODULE]

    except OSError:
        return False


def select_snapshots(store_root, dead_paths):
    """Select exclusively eligible repository snapshots."""
    root = Path(store_root)

    if not root.is_absolute():
        raise MaintenanceError("Expected absolute Nix store path")

    selected = set()

    for raw in dead_paths:
        if not isinstance(raw, str):
            continue

        path = Path(raw)

        if (
            raw != str(path)
            or path.parent != root
            or SNAPSHOT_NAME.fullmatch(path.name) is None
        ):
            continue

        if _repository_snapshot(path):
            selected.add(path)

    return sorted(selected)


def _execute(run, command):
    try:
        return run(
            command,
            capture_output=True,
            text=True,
            check=False,
        )

    except (OSError, UnicodeError) as error:
        raise MaintenanceError("Cannot execute Nix store command") from error


def _record(path, content):
    try:
        path.write_text(content, encoding="utf-8")

    except OSError as error:
        raise MaintenanceError("Cannot preserve maintenance evidence") from error


def maintain(action, store_root, workdir, run, report=None):
    """Preview or clean eligible repository snapshots."""
    if action not in ("preview", "clean"):
        raise MaintenanceError("Unsupported maintenance action")

    workdir = Path(workdir)

    inventory = _execute(
        run,
        ["nix-store", "--gc", "--print-dead"],
    )

    _record(workdir / "dead-paths.txt", inventory.stdout)
    _record(workdir / "inventory.log", inventory.stderr)

    if inventory.returncode != 0:
        raise MaintenanceError("Nix store inventory failed")

    selected = select_snapshots(
        store_root,
        inventory.stdout.splitlines(),
    )

    _record(
        workdir / "selected-paths.txt",
        "".join(f"{path}\n" for path in selected),
    )

    if report is not None:
        report(selected)

    if action == "preview" or not selected:
        return selected

    deletion = _execute(
        run,
        ["nix-store", "--delete", *map(str, selected)],
    )

    _record(
        workdir / "cleanup.log",
        deletion.stdout + "\n" + deletion.stderr,
    )

    if deletion.returncode != 0:
        raise MaintenanceError("Targeted Nix store deletion failed")

    return selected


def _report_selection(selected):
    print(
        f"Unreferenced repository snapshots: {len(selected)}",
        flush=True,
    )

    if not selected:
        print("No eligible repository snapshots found", flush=True)
        return

    print("=== Selected snapshot size ===", flush=True)

    result = subprocess.run(
        ["du", "-sch", "--", *map(str, selected)],
        capture_output=True,
        text=True,
        check=True,
    )

    lines = result.stdout.splitlines()

    if lines:
        print(lines[-1], flush=True)


def main():
    parser = argparse.ArgumentParser(
        description="Targeted Nix store maintenance",
    )

    parser.add_argument("action", choices=("preview", "clean"))

    arguments = parser.parse_args()
    workdir = None

    try:
        workdir = Path(
            tempfile.mkdtemp(
                prefix="hvc-nix-cleanup.",
                dir="/tmp",
            )
        )

        print(
            "=== Identify unreferenced Nix store paths ===",
            flush=True,
        )

        def report(selected):
            _report_selection(selected)

            if arguments.action == "clean" and selected:
                print(
                    "=== Delete exclusively unreferenced "
                    "repository snapshots ===",
                    flush=True,
                )

        maintain(
            arguments.action,
            STORE_ROOT,
            workdir,
            subprocess.run,
            report=report,
        )

        print("=== Verify available storage ===", flush=True)

        subprocess.run(
            ["df", "-h", ".", str(STORE_ROOT)],
            check=True,
        )

        if arguments.action == "preview":
            print("PASS: Read-only Nix store preview completed")
        else:
            print("PASS: Targeted Nix store maintenance completed")

        return 0

    except (MaintenanceError, OSError, subprocess.SubprocessError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1

    finally:
        if workdir is not None:
            print(f"Maintenance evidence: {workdir}", flush=True)


if __name__ == "__main__":
    sys.exit(main())
