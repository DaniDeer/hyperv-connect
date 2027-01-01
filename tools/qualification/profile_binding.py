"""Baseline identity binding for qualification profiles."""

import re
from pathlib import Path

from tools.development_support.evidence import (
    EvidenceError,
    _read_evidence,
)
from tools.development_support.repository import (
    RepositoryError,
    _git,
    read_committed_file,
    _repository,
)

from .config import (
    MAX_PROFILE_BYTES,
    PROFILE_NAME,
    QualificationProfile,
    QualificationProfileError,
    decode_profile,
)


PROFILE_RECEIPT = "profile.sha256"


def _require(condition, message):
    if not condition:
        raise QualificationProfileError(message)


def load_baseline_profile(root, baseline):
    """Acquire the profile from the declared baseline commit."""
    try:
        root = _repository(root)

        _require(
            isinstance(baseline, str)
            and re.fullmatch(r"[0-9a-f]{40}", baseline) is not None,
            "Invalid qualification profile baseline revision",
        )

        _require(
            _git(root, "cat-file", "-t", baseline).stdout
            == b"commit\n",
            "Qualification profile baseline is not a commit",
        )

        content = read_committed_file(
            root, baseline, PROFILE_NAME, MAX_PROFILE_BYTES
        )

        def acquire_gates():
            from tools.quality_gates.contract import (
                MAX_MANIFEST_BYTES,
                decode_manifest,
            )
            from tools.quality_gates.manifest import MANIFEST_NAME

            return decode_manifest(
                read_committed_file(
                    root,
                    baseline,
                    MANIFEST_NAME,
                    MAX_MANIFEST_BYTES,
                )
            )

        return decode_profile(content, load_gates=acquire_gates)

    except (RepositoryError, OSError, UnicodeError) as error:
        raise QualificationProfileError(
            "Cannot acquire baseline qualification profile"
        ) from error


def _identity(profile):
    _require(
        isinstance(profile, QualificationProfile)
        and re.fullmatch(
            r"[0-9a-f]{64}",
            profile.identity,
        ) is not None,
        "Invalid qualification profile identity",
    )

    return profile.identity + "\n"


def record_profile_identity(directory, profile):
    """Record the immutable qualification profile identity."""
    identity = _identity(profile)

    try:
        with (Path(directory) / PROFILE_RECEIPT).open(
            "x",
            encoding="ascii",
        ) as stream:
            stream.write(identity)

    except OSError as error:
        raise QualificationProfileError(
            "Cannot record qualification profile identity"
        ) from error


def verify_profile_identity(directory, profile):
    """Verify the recorded qualification profile identity."""
    expected = _identity(profile)

    try:
        actual = _read_evidence(
            Path(directory) / PROFILE_RECEIPT,
            128,
        )

    except (EvidenceError, OSError, UnicodeError) as error:
        raise QualificationProfileError(
            "Cannot acquire qualification profile identity"
        ) from error

    _require(
        actual == expected,
        "Qualification profile identity mismatch",
    )
