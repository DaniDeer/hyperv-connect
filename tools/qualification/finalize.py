"""Final development milestone qualification."""

import argparse
import os
import signal
import subprocess
import sys
import tempfile
import threading
from collections import deque
from pathlib import Path

from .commit import (
    CommitError,
    MAX_LOG_BYTES,
    _read_evidence,
    _verify_canonical_evidence,
)
from .contract import ContractError
from tools.development_support.progress import ConsoleProgress
from .phases import (
    PhaseError,
    _paths,
    _receipt,
    _session,
    _verify_predecessors,
    _write_new,
)
from .profile_binding import verify_profile_identity
from .repository import (
    RepositoryError,
    _git,
    DELETED_IDENTITY_PREFIX,
    record_change_identities,
    verify_change_identities,
    verify_scope,
)


class FinalizationError(RuntimeError):
    """Final milestone qualification failure."""


def _require(condition, message):
    if not condition:
        raise FinalizationError(message)


def _heartbeat(stopped, progress):
    while not stopped.wait(progress.interval):
        progress.tick()


def _terminate(process):
    try:
        os.killpg(process.pid, signal.SIGTERM)
    except ProcessLookupError:
        pass

    try:
        process.wait(timeout=10)

    except subprocess.TimeoutExpired:
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass

        process.wait()


def _run_canonical(root, command, log_path):
    progress = ConsoleProgress(
        sys.stdout,
        "canonical qualification",
    )
    stopped = threading.Event()
    diagnostics = deque(maxlen=50)

    heartbeat = threading.Thread(
        target=_heartbeat,
        args=(stopped, progress),
        daemon=True,
    )

    with log_path.open("xb") as log:
        process = subprocess.Popen(
            command,
            cwd=root,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            start_new_session=True,
        )

        heartbeat.start()

        try:
            with process.stdout:
                for line in process.stdout:
                    log.write(line)
                    log.flush()

                    text = line.decode(
                        "utf-8",
                        errors="replace",
                    ).rstrip()

                    if text.startswith("=== Running ") and text.endswith(" ==="):
                        diagnostics.clear()

                    if not text.startswith((
                        "GATE-CACHE-EVIDENCE:",
                        "RACE-PACKAGE-CACHE-EVIDENCE:",
                    )):
                        diagnostics.append(text[-2000:])

                    if text.startswith((
                        "=== Running ",
                        "PASS: verify-",
                        "CACHED: verify-",
                        "CACHE ",
                        "RACE CACHE ",
                        "All ",
                    )):
                        progress.message(text)

                        if text.startswith("=== Running ") and text.endswith(" ==="):
                            progress.set_task(text[12:-4])
                            progress.tick()

            returncode = process.wait()

            if returncode != 0:
                progress.message("")
                progress.message(
                    "=== Canonical qualification failure diagnostics ==="
                )

                for diagnostic in diagnostics:
                    progress.message(diagnostic)

            return returncode

        except BaseException:
            _terminate(process)
            raise

        finally:
            stopped.set()
            heartbeat.join()
            progress.close()


def _verify_boundaries(root, directory, manifest, digest):
    _verify_predecessors(
        root,
        directory,
        manifest,
        digest,
        "boundary",
    )

    boundary = _receipt(
        directory,
        manifest,
        digest,
        "boundary",
    )

    verify_change_identities(
        root,
        manifest,
        boundary["identities"],
    )


def _ensure_not_finalized(directory):
    for name in (
        "milestone.sha256",
        "milestone.deleted.sha256",
        "canonical.log",
        "committed-revision.txt",
        "published-revision.txt",
    ):
        _require(
            not os.path.lexists(directory / name),
            "Existing final qualification evidence",
        )


def finalize_qualification(root, evidence, run=None, *, cached=False):
    """Qualify all declared milestone changes for integration."""
    attempt = None

    try:
        root, directory, manifest, digest, profile = _session(
            root,
            evidence,
        )

        _ensure_not_finalized(directory)

        _verify_boundaries(
            root,
            directory,
            manifest,
            digest,
        )

        _require(
            not cached or bool(profile.cached_command),
            "Cached qualification is not enabled by the baseline profile",
        )

        command = profile.cached_command if cached else profile.fresh_command

        roles = {
            entry["role"]
            for entry in manifest["files"]
        }

        verify_scope(root, manifest, roles)

        identities = record_change_identities(
            root,
            manifest,
            _paths(manifest, roles),
        )

        attempt = Path(tempfile.mkdtemp(
            prefix="final-attempt.",
            dir=directory,
        ))

        executor = _run_canonical if run is None else run

        log = attempt / "canonical.log"

        returncode = executor(
            root,
            list(command),
            log,
        )

        _write_new(
            attempt / "exit-code.txt",
            f"{returncode}\n",
        )

        _require(
            type(returncode) is int and returncode == 0,
            "Canonical qualification failed",
        )

        _verify_canonical_evidence(
            attempt,
            profile,
            allow_cached=cached,
        )

        verify_profile_identity(directory, profile)

        verify_scope(root, manifest, roles)
        verify_change_identities(
            root,
            manifest,
            identities,
        )

        repository = _git(root, "fsck", "--full")

        (attempt / "repository-integrity.log").write_bytes(
            repository.stdout + repository.stderr
        )

        _verify_boundaries(
            root,
            directory,
            manifest,
            digest,
        )

        _ensure_not_finalized(directory)
        verify_profile_identity(directory, profile)

        present = {
            path: identity
            for path, identity in identities.items()
            if not identity.startswith(DELETED_IDENTITY_PREFIX)
        }

        deleted = {
            path: identity.removeprefix(DELETED_IDENTITY_PREFIX)
            for path, identity in identities.items()
            if identity.startswith(DELETED_IDENTITY_PREFIX)
        }

        payload = "".join(
            f"{identity}  {path}\n"
            for path, identity in sorted(present.items())
        )

        deletion_payload = "".join(
            f"{identity}  {path}\n"
            for path, identity in sorted(deleted.items())
        )

        _write_new(
            directory / "canonical.log",
            _read_evidence(log, MAX_LOG_BYTES),
        )

        if deleted:
            _write_new(
                directory / "milestone.deleted.sha256",
                deletion_payload,
            )

        _write_new(
            directory / "milestone.sha256",
            payload,
        )

        return identities

    except (
        FinalizationError,
        PhaseError,
        CommitError,
        ContractError,
        RepositoryError,
        RuntimeError,
        OSError,
        UnicodeError,
        ValueError,
    ) as error:
        detail = str(error)

        if attempt is not None:
            detail += f". Attempt evidence: {attempt}"

        raise FinalizationError(detail) from error


def main():
    parser = argparse.ArgumentParser(
        description="Finalize an independently qualified milestone",
    )

    parser.add_argument("evidence")
    parser.add_argument("--cached", action="store_true")

    arguments = parser.parse_args()

    try:
        finalize_qualification(
            Path.cwd(),
            arguments.evidence,
            cached=arguments.cached,
        )

    except FinalizationError as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1

    except KeyboardInterrupt:
        print(
            "CANCELLED: Final qualification interrupted",
            file=sys.stderr,
        )
        return 130

    print(f"Qualification directory: {arguments.evidence}")
    print("PASS: Final development milestone qualified")

    return 0


if __name__ == "__main__":
    sys.exit(main())
