"""Declarative quality gate execution plan."""

import argparse
import os
import stat
import sys
from pathlib import Path

from .contract import GateManifestError
from .manifest import load_baseline_manifest, load_manifest


class GatePlanError(GateManifestError):
    """Invalid quality gate execution plan."""


def _verify_script(root, gate):
    path = root
    parts = gate.script.split("/")

    try:
        for index, part in enumerate(parts):
            path = path / part
            metadata = path.lstat()

            if index < len(parts) - 1:
                if not stat.S_ISDIR(metadata.st_mode):
                    raise GatePlanError(
                        f"Invalid script parent: {gate.id}",
                    )

                continue

            if (
                not stat.S_ISREG(metadata.st_mode)
                or metadata.st_nlink != 1
                or not metadata.st_mode & 0o111
                or not os.access(path, os.X_OK)
            ):
                raise GatePlanError(
                    f"Invalid executable script: {gate.id}",
                )

    except OSError as error:
        raise GatePlanError(
            f"Cannot acquire gate script: {gate.id}",
        ) from error


def load_plan(root, *, baseline=None):
    """Acquire and validate the complete execution plan."""
    manifest = (
        load_manifest(root)
        if baseline is None
        else load_baseline_manifest(root, baseline)
    )

    repository = Path(root)

    for gate in manifest.gates:
        _verify_script(repository, gate)

    return manifest


def main():
    parser = argparse.ArgumentParser(
        description="Validate a declarative quality gate plan",
    )
    parser.add_argument("root")
    parser.add_argument("--baseline")
    arguments = parser.parse_args()

    try:
        plan = load_plan(arguments.root, baseline=arguments.baseline)

    except GateManifestError as error:
        print(f"ERROR: {error}", file=sys.stderr)
        return 1

    for gate in plan.gates:
        print(
            gate.id,
            gate.package,
            gate.script,
            gate.cache,
            sep="\t",
        )

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
