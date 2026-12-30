"""Controlled RED, GREEN, and Boundary qualification phases."""

import argparse
import hashlib
import json
import os
import re
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

from .commit import (
    CommitError,
    _evidence_directory,
    _head,
    _read_evidence,
)
from .contract import (
    ContractError,
    _unique_object,
    load_manifest,
)
from .repository import (
    RepositoryError,
    _repository,
    DELETED_IDENTITY_PREFIX,
    record_change_identities,
    verify_baseline,
    verify_change_identities,
    verify_scope,
)
from .profile_binding import (
    load_baseline_profile,
    record_profile_identity,
    verify_profile_identity,
)
from .test_runner import (
    RunnerError,
    build_test_command,
    verify_test_output,
)


BASE_ROLES = {"implementation", "regression"}
BOUNDARY_ROLES = BASE_ROLES | {"boundary"}

PHASE_ROLES = {
    "red": BASE_ROLES,
    "green": BASE_ROLES,
    "boundary": BOUNDARY_ROLES,
}

RECEIPT_FIELDS = {
    "schemaVersion",
    "phase",
    "baseline",
    "manifestSHA256",
    "identities",
}


class PhaseError(RuntimeError):
    """Development qualification phase failure."""


def _require(condition, message):
    if not condition:
        raise PhaseError(message)


def _paths(manifest, roles):
    return [
        entry["path"]
        for entry in manifest["files"]
        if entry["role"] in roles
    ]


def _write_new(path, content):
    with path.open("x", encoding="utf-8") as stream:
        stream.write(content)


def _json_text(value):
    return json.dumps(
        value,
        sort_keys=True,
        indent=2,
    ) + "\n"


def _digest(content):
    return hashlib.sha256(
        content.encode("utf-8")
    ).hexdigest()


def start_qualification(root, manifest_path):
    """Establish an immutable development qualification session."""
    try:
        root = _repository(root)

        manifest = load_manifest(root / manifest_path)

        verify_baseline(root, manifest)

        profile = load_baseline_profile(
            root,
            manifest["baseline"],
        )

        git_directory = root / ".git"

        _require(
            stat.S_ISDIR(git_directory.lstat().st_mode),
            "Expected regular Git metadata directory",
        )

        base = git_directory / profile.evidence_directory
        base.mkdir(exist_ok=True)

        _require(
            stat.S_ISDIR(base.lstat().st_mode),
            "Unsafe qualification evidence root",
        )

        directory = Path(tempfile.mkdtemp(
            prefix=manifest["id"] + ".",
            dir=base,
        ))

        payload = _json_text(manifest)

        _write_new(directory / "manifest.json", payload)

        _write_new(
            directory / "manifest.sha256",
            _digest(payload) + "\n",
        )

        _write_new(
            directory / "source-revision.txt",
            manifest["baseline"] + "\n",
        )

        record_profile_identity(directory, profile)

        return directory.relative_to(root).as_posix()

    except (
        ContractError,
        RepositoryError,
        RuntimeError,
        ValueError,
        OSError,
    ) as error:
        raise PhaseError(str(error)) from error


def _session(root, evidence):
    root = _repository(root)

    revision = _head(root)
    profile = load_baseline_profile(root, revision)

    directory = _evidence_directory(
        root,
        evidence,
        profile=profile,
    )

    verify_profile_identity(directory, profile)

    payload = _read_evidence(
        directory / "manifest.json",
        65536,
    )

    digest = _read_evidence(
        directory / "manifest.sha256",
        128,
    ).strip()

    _require(
        _digest(payload) == digest,
        "Qualification manifest identity changed",
    )

    manifest = load_manifest(directory / "manifest.json")

    baseline = _read_evidence(
        directory / "source-revision.txt",
        128,
    ).strip()

    _require(
        baseline == manifest["baseline"] == revision,
        "Qualification session baseline mismatch",
    )

    return root, directory, manifest, digest, profile


def _receipt(directory, manifest, digest, phase):
    payload = _read_evidence(
        directory / f"{phase}.json",
        256 * 600,
    )

    value = json.loads(
        payload,
        object_pairs_hook=_unique_object,
    )

    _require(
        isinstance(value, dict)
        and set(value) == RECEIPT_FIELDS
        and type(value["schemaVersion"]) is int
        and value["schemaVersion"] == 1
        and value["phase"] == phase
        and value["baseline"] == manifest["baseline"]
        and value["manifestSHA256"] == digest,
        "Invalid predecessor phase evidence",
    )

    identities = value["identities"]

    expected = set(_paths(manifest, PHASE_ROLES[phase]))

    _require(
        isinstance(identities, dict)
        and set(identities) == expected,
        "Invalid predecessor phase identity scope",
    )

    operations = {
        entry["path"]: entry["operation"]
        for entry in manifest["files"]
    }

    for path, identity in identities.items():
        pattern = r"[0-9a-f]{64}"

        if operations[path] == "delete":
            pattern = DELETED_IDENTITY_PREFIX + pattern

        _require(
            isinstance(identity, str)
            and re.fullmatch(pattern, identity) is not None,
            "Invalid predecessor file identity",
        )

    return value


def _verify_predecessors(root, directory, manifest, digest, phase):
    if phase == "red":
        _require(
            not any(
                os.path.lexists(directory / f"{previous}.json")
                for previous in PHASE_ROLES
            ),
            "Independent RED evidence cannot be replaced",
        )

        return

    red = _receipt(directory, manifest, digest, "red")

    protected = {
        entry["path"]: red["identities"][entry["path"]]
        for entry in manifest["files"]
        if (
            entry["role"] == "regression"
            or entry["operation"] == "delete"
        )
        and entry["path"] in red["identities"]
    }

    verify_change_identities(root, manifest, protected)

    if phase == "boundary":
        green = _receipt(
            directory,
            manifest,
            digest,
            "green",
        )

        verify_change_identities(
            root,
            manifest,
            green["identities"],
        )


def _scope(root, manifest, phase):
    if phase == "green":
        try:
            verify_scope(root, manifest, BOUNDARY_ROLES)
            return BOUNDARY_ROLES

        except RepositoryError:
            pass

    roles = PHASE_ROLES[phase]

    verify_scope(root, manifest, roles)

    return roles


def _archive_previous(directory, attempt, manifest, digest, phase):
    invalidated = {
        "red": (),
        "green": ("green", "boundary"),
        "boundary": ("boundary",),
    }[phase]

    for previous in invalidated:
        path = directory / f"{previous}.json"

        if os.path.lexists(path):
            _receipt(directory, manifest, digest, previous)

            path.rename(
                attempt / f"previous-{previous}.json"
            )


def _go_environment():
    environment = os.environ.copy()

    for variable in (
        "GOOS",
        "GOARCH",
        "GOEXPERIMENT",
    ):
        environment.pop(variable, None)

    environment.update({
        "GOENV": "off",
        "GOFLAGS": "",
        "GOWORK": "off",
        "GOTOOLCHAIN": "local",
        "CGO_ENABLED": "1",
    })

    return environment


def _log_output(path, content):
    if isinstance(content, str):
        content = content.encode("utf-8")

    with path.open("xb") as stream:
        stream.write(content or b"")


def _execute_suite(
    root, attempt, suite, phase, repetitions, index, run, profile,
):
    command = build_test_command(
        suite,
        phase,
        repetitions,
        timeout_seconds=profile.go_test_timeout_seconds,
    )

    _write_new(
        attempt / f"suite-{index}.command.json",
        _json_text(command),
    )

    print(
        f"RUNNING: {phase} {suite['package']}",
        flush=True,
    )

    stdout = attempt / f"suite-{index}.stdout.jsonl"
    stderr = attempt / f"suite-{index}.stderr.log"

    try:
        result = run(
            command,
            cwd=root,
            env=_go_environment(),
            capture_output=True,
            text=True,
            encoding="utf-8",
            timeout=profile.go_process_timeout_seconds,
            check=False,
        )

    except subprocess.TimeoutExpired as error:
        _log_output(stdout, error.stdout)
        _log_output(stderr, error.stderr)

        raise PhaseError(
            "Go qualification execution timed out"
        ) from error

    _log_output(stdout, result.stdout)
    _log_output(stderr, result.stderr)

    _write_new(
        attempt / f"suite-{index}.exit-code.txt",
        f"{result.returncode}\n",
    )

    _require(
        not result.stderr,
        "Unexpected Go qualification process stderr",
    )

    verify_test_output(
        result.stdout,
        suite,
        phase,
        repetitions,
        result.returncode,
    )

    print(
        f"PASS: {phase} {suite['package']}",
        flush=True,
    )


def qualify_phase(root, evidence, phase, run=None):
    """Execute and record an explicitly selected qualification phase."""
    attempt = None

    try:
        _require(
            isinstance(phase, str) and phase in PHASE_ROLES,
            "Invalid qualification phase",
        )

        root, directory, manifest, digest, profile = _session(
            root,
            evidence,
        )

        _verify_predecessors(
            root,
            directory,
            manifest,
            digest,
            phase,
        )

        roles = _scope(root, manifest, phase)

        protected = record_change_identities(
            root,
            manifest,
            _paths(manifest, roles),
        )

        attempt = Path(tempfile.mkdtemp(
            prefix=f"{phase}-attempt.",
            dir=directory,
        ))

        _archive_previous(
            directory,
            attempt,
            manifest,
            digest,
            phase,
        )

        executor = subprocess.run if run is None else run

        for index, suite in enumerate(manifest["suites"], 1):
            _execute_suite(
                root,
                attempt,
                suite,
                phase,
                manifest["repetitions"],
                index,
                executor,
                profile,
            )

            verify_profile_identity(directory, profile)
            verify_scope(root, manifest, roles)
            verify_change_identities(
                root,
                manifest,
                protected,
            )

        value = {
            "schemaVersion": 1,
            "phase": phase,
            "baseline": manifest["baseline"],
            "manifestSHA256": digest,
            "identities": {
                path: protected[path]
                for path in _paths(manifest, PHASE_ROLES[phase])
            },
        }

        payload = _json_text(value)

        _write_new(
            attempt / "receipt.json",
            payload,
        )

        _write_new(
            directory / f"{phase}.json",
            payload,
        )

        return value

    except (
        PhaseError,
        ContractError,
        CommitError,
        RepositoryError,
        RunnerError,
        RuntimeError,
        OSError,
        UnicodeError,
        ValueError,
        RecursionError,
    ) as error:
        detail = f"{error}"

        if attempt is not None:
            detail += f". Attempt evidence: {attempt}"

        raise PhaseError(detail) from error


def main():
    parser = argparse.ArgumentParser(
        description="Execute a declared qualification phase",
    )

    parser.add_argument(
        "phase",
        choices=("start", "red", "green", "boundary"),
    )

    parser.add_argument("input")

    arguments = parser.parse_args()

    try:
        if arguments.phase == "start":
            evidence = start_qualification(
                Path.cwd(),
                arguments.input,
            )

            print(f"Qualification directory: {evidence}")
            print("PASS: Qualification session established")

        else:
            qualify_phase(
                Path.cwd(),
                arguments.input,
                arguments.phase,
            )

            print(
                f"PASS: Qualification phase {arguments.phase}"
            )

    except PhaseError as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1

    return 0


if __name__ == "__main__":
    sys.exit(main())
