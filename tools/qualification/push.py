"""Explicit publication of qualified milestone commits."""

import argparse
import os
import re
import subprocess
import sys
from pathlib import Path

from .commit import (
    CommitError,
    _evidence_directory,
    _head,
    _read_baseline,
    _read_evidence,
    _read_identities,
    _verify_canonical_evidence,
    _verify_commit,
)
from .profile_binding import (
    load_baseline_profile,
    verify_profile_identity,
)
from .repository import (
    RepositoryError,
    _git,
    _repository,
    _verify_index_visibility,
)


class PushError(RuntimeError):
    """Qualified milestone publication failure."""


def _require(condition, message):
    if not condition:
        raise PushError(message)


def _revision_file(path):
    revision = _read_evidence(path, 128).strip()

    _require(
        re.fullmatch(r"[0-9a-f]{40}", revision) is not None,
        "Invalid recorded revision",
    )

    return revision


def _configuration(root, key):
    values = _git(
        root,
        "config",
        "--get-all",
        key,
    ).stdout.decode("utf-8").splitlines()

    _require(
        len(values) == 1 and bool(values[0]),
        "Missing or ambiguous branch configuration",
    )

    return values[0]


def _publication_destination(root):
    branch = _git(
        root,
        "symbolic-ref",
        "--quiet",
        "--short",
        "HEAD",
    ).stdout.decode("utf-8").strip()

    remote = _configuration(root, f"branch.{branch}.remote")
    reference = _configuration(root, f"branch.{branch}.merge")

    _require(
        re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}", remote)
        is not None,
        "Invalid configured publication remote",
    )

    _require(
        reference == f"refs/heads/{branch}",
        "Local branch and upstream branch differ",
    )

    urls = _git(
        root,
        "remote",
        "get-url",
        "--push",
        "--all",
        remote,
    ).stdout.decode("utf-8").splitlines()

    _require(
        len(urls) == 1
        and bool(urls[0])
        and not urls[0].startswith("-"),
        "Missing or ambiguous remote publication URL",
    )

    return remote, urls[0], reference


def _remote_git(root, *arguments):
    supported_authentication = {
        "GIT_ASKPASS",
        "GIT_SSH",
        "GIT_SSH_COMMAND",
        "GIT_SSL_CAINFO",
        "GIT_SSL_CAPATH",
        "GIT_TERMINAL_PROMPT",
    }

    environment = {
        key: value
        for key, value in os.environ.items()
        if not key.startswith("GIT_")
        or key in supported_authentication
    }

    try:
        result = subprocess.run(
            ["git", *arguments],
            cwd=root,
            env=environment,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )

    except OSError as error:
        raise PushError("Cannot execute remote Git operation") from error

    _require(
        result.returncode == 0,
        f"Remote Git operation failed: {arguments[0]}",
    )

    return result.stdout


def _remote_revision(root, url, reference):
    payload = _remote_git(
        root,
        "ls-remote",
        "--exit-code",
        "--refs",
        "--",
        url,
        reference,
    )

    lines = payload.decode("utf-8").splitlines()

    _require(
        len(lines) == 1,
        "Unexpected remote branch inventory",
    )

    revision, separator, observed_reference = lines[0].partition("\t")

    _require(
        bool(separator)
        and observed_reference == reference
        and re.fullmatch(r"[0-9a-f]{40}", revision) is not None,
        "Invalid remote branch revision",
    )

    return revision


def _verify_local_milestone(root, directory, profile, expected_baseline):
    baseline = _read_baseline(directory)

    _require(
        baseline == expected_baseline,
        "Qualified publication baseline mismatch",
    )

    verify_profile_identity(directory, profile)

    revision = _revision_file(
        directory / "committed-revision.txt"
    )

    _require(
        _head(root) == revision,
        "Current revision differs from qualified commit",
    )

    _verify_canonical_evidence(directory, profile)

    identities = _read_identities(directory)

    _verify_index_visibility(root)

    message = _git(
        root,
        "log",
        "-1",
        "--format=%B",
        revision,
    ).stdout.decode("utf-8").rstrip("\n")

    _verify_commit(
        root,
        revision,
        baseline,
        identities,
        message,
    )

    return baseline, revision


def push_qualified(root, evidence):
    """Publish exclusively the explicitly qualified commit."""
    attempted = False

    try:
        root = _repository(root)

        parent = _git(
            root, "rev-parse", "HEAD^"
        ).stdout.decode("ascii").strip()

        profile = load_baseline_profile(root, parent)

        directory = _evidence_directory(
            root,
            evidence,
            profile=profile,
            committed=True,
        )

        baseline, revision = _verify_local_milestone(
            root,
            directory,
            profile,
            parent,
        )

        receipt = directory / "published-revision.txt"

        recorded = os.path.lexists(receipt)

        if recorded:
            _require(
                _revision_file(receipt) == revision,
                "Publication receipt revision mismatch",
            )

        remote, url, reference = _publication_destination(root)

        observed = _remote_revision(root, url, reference)

        if observed != revision:
            _require(
                observed == baseline,
                "Remote branch differs from qualified baseline",
            )

            _require(
                not recorded,
                "Previously published remote revision changed",
            )

            attempted = True

            _remote_git(
                root,
                "push",
                "--porcelain",
                "--no-force",
                "--no-follow-tags",
                "--recurse-submodules=no",
                "--",
                remote,
                f"{revision}:{reference}",
            )

        _require(
            _remote_revision(root, url, reference) == revision,
            "Remote publication identity verification failed",
        )

        _verify_local_milestone(root, directory, profile, parent)

        if not recorded:
            with receipt.open("x", encoding="utf-8") as stream:
                stream.write(revision + "\n")

        return revision

    except (
        PushError,
        CommitError,
        RepositoryError,
        RuntimeError,
        ValueError,
        OSError,
        UnicodeError,
    ) as error:
        detail = (
            "Verify remote publication state before retrying"
            if attempted
            else "No push authorized"
        )

        raise PushError(f"{error}. {detail}") from error


def main():
    parser = argparse.ArgumentParser(
        description="Publish an explicitly qualified milestone",
    )

    parser.add_argument("evidence")

    arguments = parser.parse_args()

    try:
        revision = push_qualified(
            Path.cwd(),
            arguments.evidence,
        )

    except PushError as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1

    print(f"Published revision: {revision}")
    print("PASS: Qualified milestone publication verified")

    return 0


if __name__ == "__main__":
    sys.exit(main())
