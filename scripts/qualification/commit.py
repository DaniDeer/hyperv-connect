"""Controlled integration of qualified development milestones."""

import argparse
import hashlib
import os
import re
import stat
import sys
from pathlib import Path

from contract import _valid_commit_message, _valid_path
from repository import (
    RepositoryError,
    _baseline_tree,
    _git,
    _records,
    _repository,
    verify_identities,
    verify_scope,
)


GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)


CACHED_TEST_START = "=== Cached Go test evidence ==="

MAX_LOG_BYTES = 16 * 1024 * 1024
MAX_IDENTITY_BYTES = 256 * 600


class CommitError(RuntimeError):
    """Qualified milestone integration failure."""


def _require(condition, message):
    if not condition:
        raise CommitError(message)


def _evidence_directory(root, evidence, committed=False):
    _require(
        isinstance(evidence, str)
        and re.fullmatch(
            r"\.git/hvc-qualification/[A-Za-z0-9][A-Za-z0-9._-]{0,127}",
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
    descriptor = os.open(
        path,
        os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
    )

    with os.fdopen(descriptor, "rb") as stream:
        _require(
            stat.S_ISREG(os.fstat(stream.fileno()).st_mode),
            "Invalid qualification evidence file",
        )

        payload = stream.read(limit + 1)

    _require(
        len(payload) <= limit,
        "Qualification evidence exceeds size limit",
    )

    return payload.decode("utf-8")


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


def _read_identities(directory):
    payload = _read_evidence(
        directory / "milestone.sha256",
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


def _verify_canonical_evidence(directory):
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

    for index, line in enumerate(lines):
        match = re.fullmatch(
            r"PASS: verify-([a-z-]+)\.sh \([0-9]+s\)",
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
                and bool(observed)
                and observed[-1][1] == "code"
                and observed[-1][0] < cache_starts[0] < index,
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

            from cache_storage import _valid_log

            _require(
                _valid_log(replay)
                and hashlib.sha256(
                    replay.encode("utf-8")
                ).hexdigest() == match.group(2),
                "Cached test evidence identity mismatch",
            )

            cache_ends.append(index)
            observed.append((index, "tests"))

        if re.fullmatch(
            r"All 6 quality gates passed in [0-9]+s\.",
            line,
        ):
            summary.append(index)

    _require(
        len(cache_starts) == len(cache_ends) <= 1,
        "Incomplete cached qualification evidence",
    )

    _require(
        tuple(gate for _, gate in observed) == GATES,
        "Incomplete or inconsistent canonical qualification evidence",
    )

    _require(
        len(summary) == 1 and summary[0] > observed[-1][0],
        "Missing canonical qualification completion evidence",
    )

def _head(root):
    return _git(root, "rev-parse", "HEAD").stdout.decode("ascii").strip()


def _manifest(root, baseline, identities):
    tree = _baseline_tree(root)

    return {
        "baseline": baseline,
        "files": [
            {
                "path": path,
                "operation": "modify" if path in tree else "add",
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


def _path_set(payload):
    return {
        os.fsdecode(path)
        for path in _records(payload)
    }


def _verify_blob_identities(root, identities, prefix):
    for path, digest in identities.items():
        content = _git(
            root,
            "cat-file",
            "blob",
            f"{prefix}:{path}",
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

    staged = _path_set(
        _git(
            root,
            "diff",
            "--cached",
            "--name-only",
            "--no-renames",
            "-z",
        ).stdout
    )

    _require(
        staged == set(identities),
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

    verify_identities(root, identities)
    _verify_blob_identities(root, identities, "")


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

    changed = _path_set(
        _git(
            root,
            "diff-tree",
            "--no-commit-id",
            "--name-only",
            "--no-renames",
            "-r",
            "-z",
            revision,
        ).stdout
    )

    _require(
        changed == set(identities),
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

    _verify_blob_identities(root, identities, revision)
    verify_identities(root, identities)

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

        directory = _evidence_directory(root, evidence)

        baseline = _read_baseline(directory)
        identities = _read_identities(directory)

        _verify_canonical_evidence(directory)

        _require(
            _head(root) == baseline,
            "Qualified baseline revision mismatch",
        )

        manifest = _manifest(root, baseline, identities)

        verify_scope(root, manifest, {"implementation"})
        verify_identities(root, identities)

        paths = list(identities)

        _verify_filter_identity(root, paths)

        staged = True

        _git(root, "add", "--", *paths)

        _verify_staging(root, baseline, identities)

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

    except (CommitError, RepositoryError, OSError, UnicodeError) as error:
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
