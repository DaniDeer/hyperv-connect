"""Controlled integration of qualified development milestones."""

import argparse
import hashlib
import os
import re
import stat
import sys
from pathlib import Path

from .contract import (
    ContractError,
    _valid_commit_message,
    _valid_path,
    load_manifest,
)
from tools.development_support.evidence import (
    CACHED_TEST_START,
    GENERIC_CACHE_PREFIX,
    decode_generic_gate_receipt,
    MAX_LOG_BYTES,
    EvidenceError,
    _read_evidence as _read_bounded_evidence,
    validate_test_log,
)
from tools.development_support.race_receipt import (
    RACE_RECEIPT_PREFIX,
    decode_race_receipt,
)
from .profile_binding import (
    load_baseline_profile,
    verify_profile_identity,
)
from .repository import (
    RepositoryError,
    DELETED_IDENTITY_PREFIX,
    _baseline_tree,
    _file_status,
    _git,
    _records,
    _repository,
    verify_change_identities,
    verify_identities,
    verify_scope,
)


MAX_IDENTITY_BYTES = 256 * 600


class CommitError(RuntimeError):
    """Qualified milestone integration failure."""


def _require(condition, message):
    if not condition:
        raise CommitError(message)


def _evidence_directory(root, evidence, *, profile, committed=False):
    _require(
        isinstance(evidence, str)
        and re.fullmatch(
            rf"\.git/{re.escape(profile.evidence_directory)}/"
            r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}",
            evidence,
        ) is not None,
        "Invalid qualification evidence directory",
    )

    current = root

    for component in evidence.split("/"):
        current = current / component

        _require(
            stat.S_ISDIR(current.lstat().st_mode),
            "Unsafe qualification evidence directory",
        )

    if not committed:
        _require(
            not os.path.lexists(current / "committed-revision.txt"),
            "Qualification evidence has already been committed",
        )

    return current


def _read_evidence(path, limit):
    try:
        return _read_bounded_evidence(path, limit)
    except EvidenceError as error:
        raise CommitError(str(error)) from error


def _read_baseline(directory):
    revision = _read_evidence(
        directory / "source-revision.txt",
        128,
    ).strip()

    _require(
        re.fullmatch(r"[0-9a-f]{40}", revision) is not None,
        "Invalid qualified baseline revision",
    )

    return revision


def _read_identity_file(path):
    payload = _read_evidence(
        path,
        MAX_IDENTITY_BYTES,
    )

    identities = {}
    casefolded = set()

    for line in payload.splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  (.+)", line)

        _require(
            match is not None,
            "Invalid qualified file identity record",
        )

        digest, path = match.groups()

        _require(
            _valid_path(path),
            "Invalid qualified file path",
        )

        _require(
            path.casefold() not in casefolded,
            "Duplicate qualified file identity",
        )

        identities[path] = digest
        casefolded.add(path.casefold())

    _require(
        1 <= len(identities) <= 256,
        "Invalid qualified file count",
    )

    return identities



def _read_identities(directory):
    present = _read_identity_file(
        directory / "milestone.sha256",
    )

    deletion_path = directory / "milestone.deleted.sha256"

    deleted = {}

    if os.path.lexists(deletion_path):
        deleted = _read_identity_file(deletion_path)

    _require(
        not (
            {path.casefold() for path in present}
            & {path.casefold() for path in deleted}
        ),
        "Overlapping present and deleted file identities",
    )

    identities = dict(present)

    identities.update({
        path: DELETED_IDENTITY_PREFIX + digest
        for path, digest in deleted.items()
    })

    _require(
        len(identities) <= 256,
        "Invalid combined qualified file count",
    )

    manifest_path = directory / "manifest.json"
    manifest_digest_path = directory / "manifest.sha256"

    if (
        deleted
        or os.path.lexists(manifest_path)
        or os.path.lexists(manifest_digest_path)
    ):
        payload = _read_evidence(manifest_path, 65536)

        expected_digest = _read_evidence(
            manifest_digest_path,
            128,
        ).strip()

        _require(
            hashlib.sha256(
                payload.encode("utf-8")
            ).hexdigest() == expected_digest,
            "Qualified manifest identity changed",
        )

        try:
            manifest = load_manifest(manifest_path)
        except ContractError as error:
            raise CommitError(str(error)) from error

        _require(
            _read_evidence(manifest_path, 65536) == payload,
            "Qualified manifest changed during acquisition",
        )

        _require(
            manifest["baseline"] == _read_baseline(directory),
            "Qualified manifest baseline mismatch",
        )

        _require(
            {entry["path"] for entry in manifest["files"]}
            == set(identities),
            "Qualified manifest file scope mismatch",
        )

        _require(
            {
                entry["path"]
                for entry in manifest["files"]
                if entry["operation"] == "delete"
            }
            == set(deleted),
            "Qualified manifest deletion scope mismatch",
        )

    return identities


def _verify_canonical_evidence(directory, profile, *, allow_cached=True):
    payload = _read_evidence(
        directory / "canonical.log",
        MAX_LOG_BYTES,
    )

    raw_lines = payload.splitlines(keepends=True)

    lines = [
        line.rstrip("\r\n")
        for line in raw_lines
    ]

    observed = []
    summary = []
    cache_starts = []
    cache_ends = []
    generic_start = None
    race_active = False
    race_seen = False
    race_packages = set()
    race_pending = None

    for index, line in enumerate(lines):
        if generic_start is not None:
            try:
                gate = decode_generic_gate_receipt(
                    lines[generic_start], line
                )

            except EvidenceError as error:
                raise CommitError(str(error)) from error

            position = len(observed)

            _require(
                allow_cached
                and bool(profile.cached_command)
                and gate in profile.cached_gates
                and gate != "tests"
                and position < len(profile.gates)
                and profile.gates[position] == gate,
                "Unauthorized generic cache evidence",
            )

            observed.append((index, gate))
            generic_start = None
            continue

        if race_pending is not None:
            _require(
                line == f"RACE CACHE HIT: {race_pending}",
                "Incomplete race package cache evidence",
            )
            race_pending = None
            continue

        position = len(observed)

        if (
            position < len(profile.gates)
            and profile.gates[position] == "tests"
        ):
            if line == "=== Race-enabled regression ===":
                _require(not race_seen, "Duplicate race stage")
                race_seen = True
                race_active = True

            elif line == "=== Coverage collection ===":
                race_active = False

        if line.startswith(RACE_RECEIPT_PREFIX):
            _require(
                allow_cached
                and bool(profile.cached_command)
                and "tests" in profile.cached_gates
                and position < len(profile.gates)
                and profile.gates[position] == "tests"
                and race_active,
                "Unauthorized race package cache evidence",
            )

            try:
                package, _, _ = decode_race_receipt(line)
            except EvidenceError as error:
                raise CommitError(str(error)) from error

            _require(
                package not in race_packages,
                "Duplicate race package cache evidence",
            )

            race_packages.add(package)
            race_pending = package
            continue

        _require(
            not line.startswith("RACE CACHE HIT:"),
            "Missing race package cache receipt",
        )

        if line.startswith(GENERIC_CACHE_PREFIX):
            generic_start = index
            continue

        match = re.fullmatch(
            r"PASS: verify-([a-z0-9-]+)\.sh \([0-9]+s\)",
            line,
        )

        if match:
            observed.append((index, match.group(1)))

        if line == CACHED_TEST_START:
            cache_starts.append(index)

        if line.startswith("CACHED:"):
            match = re.fullmatch(
                r"CACHED: verify-tests\.sh "
                r"\(input=([0-9a-f]{64}) log=([0-9a-f]{64})\)",
                line,
            )

            _require(
                match is not None
                and len(cache_starts) == 1
                and not cache_ends
                and allow_cached
                and bool(profile.cached_command)
                and "tests" in profile.cached_gates
                and tuple(gate for _, gate in observed)
                == profile.gates[:profile.gates.index("tests")]
                and (not observed or observed[-1][0] < cache_starts[0])
                and cache_starts[0] < index,
                "Invalid cached qualification evidence",
            )

            replay = "".join(
                raw_lines[cache_starts[0] + 1:index]
            )

            _require(
                replay.endswith("\n"),
                "Incomplete cached test evidence",
            )

            replay = replay[:-1]

            _require(
                validate_test_log(replay)
                and hashlib.sha256(
                    replay.encode("utf-8")
                ).hexdigest() == match.group(2),
                "Cached test evidence identity mismatch",
            )

            cache_ends.append(index)
            observed.append((index, "tests"))

        if re.fullmatch(
            rf"All {len(profile.gates)} quality gates passed in [0-9]+s\.",
            line,
        ):
            summary.append(index)

    _require(
        race_pending is None
        and (not race_packages or not race_active),
        "Incomplete race package qualification evidence",
    )

    _require(
        generic_start is None,
        "Incomplete generic qualification evidence",
    )

    _require(
        len(cache_starts) == len(cache_ends) <= 1,
        "Incomplete cached qualification evidence",
    )

    _require(
        tuple(gate for _, gate in observed) == profile.gates,
        "Incomplete or inconsistent canonical qualification evidence",
    )

    _require(
        len(summary) == 1 and summary[0] > observed[-1][0],
        "Missing canonical qualification completion evidence",
    )

def _head(root):
    return _git(root, "rev-parse", "HEAD").stdout.decode("ascii").strip()


def _manifest(root, baseline, identities):
    tree = _baseline_tree(root, baseline)

    return {
        "baseline": baseline,
        "files": [
            {
                "path": path,
                "operation": (
                    "delete"
                    if identities[path].startswith(DELETED_IDENTITY_PREFIX)
                    else "modify" if path in tree else "add"
                ),
                "role": "implementation",
            }
            for path in identities
        ],
    }


def _verify_filter_identity(root, paths):
    for path in paths:
        raw = _git(
            root,
            "hash-object",
            "--no-filters",
            "--",
            path,
        ).stdout

        filtered = _git(
            root,
            "hash-object",
            f"--path={path}",
            "--",
            path,
        ).stdout

        _require(
            raw == filtered,
            "Git filters would alter qualified file content",
        )


def _change_statuses(payload):
    records = _records(payload)

    _require(
        len(records) % 2 == 0,
        "Invalid Git change status records",
    )

    changes = {}

    for index in range(0, len(records), 2):
        operation = records[index]
        path = os.fsdecode(records[index + 1])

        _require(
            operation in (b"A", b"M", b"D")
            and _valid_path(path)
            and path not in changes,
            "Invalid qualified Git change",
        )

        changes[path] = operation

    return changes


def _expected_changes(root, baseline, identities):
    manifest = _manifest(root, baseline, identities)

    statuses = {
        "add": b"A",
        "modify": b"M",
        "delete": b"D",
    }

    return {
        entry["path"]: statuses[entry["operation"]]
        for entry in manifest["files"]
    }


def _verify_worktree_identities(root, identities):
    present = {}

    for path, digest in identities.items():
        if digest.startswith(DELETED_IDENTITY_PREFIX):
            _require(
                _file_status(root, path) is None,
                "Qualified deleted file is present",
            )
        else:
            present[path] = digest

    if present:
        verify_identities(root, present)


def _verify_blob_identities(root, identities, prefix, baseline):
    for path, digest in identities.items():
        if digest.startswith(DELETED_IDENTITY_PREFIX):
            revision = baseline
            digest = digest.removeprefix(DELETED_IDENTITY_PREFIX)
        else:
            revision = prefix

        content = _git(
            root,
            "cat-file",
            "blob",
            f"{revision}:{path}",
        ).stdout

        _require(
            hashlib.sha256(content).hexdigest() == digest,
            "Git blob differs from qualified file identity",
        )


def _verify_staging(root, baseline, identities):
    _require(
        _head(root) == baseline,
        "Repository baseline changed during staging",
    )

    staged = _change_statuses(
        _git(
            root,
            "diff",
            "--cached",
            "--name-status",
            "--no-renames",
            "-z",
        ).stdout
    )

    _require(
        staged == _expected_changes(
            root,
            baseline,
            identities,
        ),
        "Staged changes differ from qualified scope",
    )

    _git(root, "diff", "--cached", "--check")
    _git(root, "diff", "--exit-code")

    _require(
        not _git(
            root,
            "ls-files",
            "--others",
            "--exclude-standard",
            "-z",
        ).stdout,
        "Unexpected untracked repository files",
    )

    _verify_worktree_identities(root, identities)
    _verify_blob_identities(root, identities, "", baseline)


def _verify_commit(root, revision, baseline, identities, message):
    parents = _git(
        root,
        "rev-list",
        "--parents",
        "-n",
        "1",
        revision,
    ).stdout.decode("ascii").split()

    _require(
        parents == [revision, baseline],
        "Committed milestone has unexpected parent identity",
    )

    changed = _change_statuses(
        _git(
            root,
            "diff-tree",
            "--no-commit-id",
            "--name-status",
            "--no-renames",
            "-r",
            "-z",
            revision,
        ).stdout
    )

    _require(
        changed == _expected_changes(
            root,
            baseline,
            identities,
        ),
        "Committed milestone differs from qualified scope",
    )

    observed_message = _git(
        root,
        "log",
        "-1",
        "--format=%B",
        revision,
    ).stdout.decode("utf-8").rstrip("\n")

    _require(
        observed_message == message,
        "Committed message differs from authorized message",
    )

    _verify_blob_identities(
        root,
        identities,
        revision,
        baseline,
    )

    _verify_worktree_identities(root, identities)

    _require(
        not _git(
            root,
            "status",
            "--porcelain=v1",
            "-z",
            "--untracked-files=all",
            "--ignore-submodules=none",
        ).stdout,
        "Repository is not clean after commit",
    )


def commit_qualified(root, evidence, message):
    """Verify and commit exclusively qualified repository changes."""
    staged = False
    revision = None

    try:
        _require(
            _valid_commit_message(message),
            "Invalid authorized commit message",
        )

        root = _repository(root)

        revision_before = _head(root)
        profile = load_baseline_profile(root, revision_before)

        directory = _evidence_directory(
            root,
            evidence,
            profile=profile,
        )

        baseline = _read_baseline(directory)

        _require(
            revision_before == baseline,
            "Qualified baseline revision mismatch",
        )

        verify_profile_identity(directory, profile)

        identities = _read_identities(directory)

        _verify_canonical_evidence(directory, profile)

        manifest = _manifest(root, baseline, identities)

        verify_scope(root, manifest, {"implementation"})
        verify_change_identities(
            root,
            manifest,
            identities,
        )

        paths = list(identities)

        present = [
            path
            for path, digest in identities.items()
            if not digest.startswith(DELETED_IDENTITY_PREFIX)
        ]

        _verify_filter_identity(root, present)

        verify_profile_identity(directory, profile)

        _require(
            _head(root) == baseline,
            "Qualified baseline revision changed",
        )

        staged = True

        _git(root, "add", "-A", "--", *paths)

        _verify_staging(root, baseline, identities)
        verify_profile_identity(directory, profile)

        _git(root, "commit", "-m", message)

        revision = _head(root)

        _verify_commit(
            root,
            revision,
            baseline,
            identities,
            message,
        )

        with (directory / "committed-revision.txt").open(
            "x",
            encoding="utf-8",
        ) as stream:
            stream.write(revision + "\n")

        return revision

    except (
        CommitError,
        RepositoryError,
        RuntimeError,
        ValueError,
        OSError,
        UnicodeError,
    ) as error:
        if revision is not None:
            detail = f"Commit {revision} requires manual verification"
        elif staged:
            detail = "Inspect the Git index before retrying"
        else:
            detail = "No staging authorized"

        raise CommitError(f"{error}. {detail}") from error


def main():
    parser = argparse.ArgumentParser(
        description="Commit an independently qualified milestone",
    )

    parser.add_argument("evidence")
    parser.add_argument("message")

    arguments = parser.parse_args()

    try:
        revision = commit_qualified(
            Path.cwd(),
            arguments.evidence,
            arguments.message,
        )

    except CommitError as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1

    print(f"Committed revision: {revision}")
    print(f"Commit message: {arguments.message}")
    print("PASS: Qualified milestone committed")

    return 0


if __name__ == "__main__":
    sys.exit(main())
