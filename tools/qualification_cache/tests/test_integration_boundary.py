"""Supplementary canonical cache proof and execution boundaries."""

import hashlib
import io
import runpy
import unittest
from pathlib import Path


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_integration.py"
        )
    )
)

from tools.qualification_cache.execution import TestGateResult, _execute_canonical
from tools.qualification_cache.gate import emit_result
from tools.qualification.commit import CommitError, commit_qualified
from tools.qualification.config import load_profile


ROOT = Path(__file__).resolve().parents[3]
PROFILE = load_profile(ROOT)

CANONICAL_COMMAND = PROFILE.fresh_command
CACHED_CANONICAL_COMMAND = PROFILE.cached_command


KEY = NAMESPACE["KEY"]
SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]
canonical_log = NAMESPACE["canonical_log"]
cached_proof = NAMESPACE["cached_proof"]


class CacheIntegrationBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheIntegrationTests"
        ]

        self.fixture = fixture_class(
            "test_fresh_canonical_evidence"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

    def test_orphaned_cache_start(self):
        evidence = (
            canonical_log()
            + "=== Cached Go test evidence ===\n"
        )

        with self.assertRaises(CommitError):
            self.fixture.verify_evidence(evidence)

    def test_invalid_cached_input_identity(self):
        proof = cached_proof().replace(KEY, "invalid")

        with self.assertRaises(CommitError):
            self.fixture.verify_evidence(canonical_log(proof))

    def test_cached_log_without_terminal_newline(self):
        proof = cached_proof(SUCCESS_LOG.rstrip("\n"))

        self.fixture.verify_evidence(canonical_log(proof))

    def test_cached_success_requires_complete_log(self):
        result = TestGateResult(0, "cached", KEY, False)

        with self.assertRaises(ValueError):
            emit_result(result, "PASS\n", 1, io.StringIO())

    def test_executed_success_requires_complete_log(self):
        result = TestGateResult(0, "executed", KEY, False)

        with self.assertRaises(ValueError):
            emit_result(result, "PASS\n", 1, io.StringIO())

    def test_signalled_execution(self):
        result = TestGateResult(-2, "executed", KEY, False)
        stream = io.StringIO()

        self.assertEqual(
            emit_result(result, "interrupted\n", 1, stream),
            130,
        )

        self.assertNotIn("PASS:", stream.getvalue())
        self.assertNotIn("CACHED:", stream.getvalue())

    def test_fresh_and_cached_command_separation(self):
        self.assertEqual(CANONICAL_COMMAND[-1], "verify-all")
        self.assertEqual(
            CACHED_CANONICAL_COMMAND[-1],
            "verify-all-cached",
        )

        self.assertEqual(
            CANONICAL_COMMAND[:-1],
            CACHED_CANONICAL_COMMAND[:-1],
        )

    def test_live_canonical_execution(self):
        root = self.fixture.root

        self.fixture.write(
            "scripts/verify-tests.sh",
            "#!/usr/bin/env bash\necho actual-test-output\n",
            executable=True,
        )

        stream = io.BytesIO()
        path = root / "tests.log"

        self.assertEqual(
            _execute_canonical(root, path, output=stream),
            0,
        )

        self.assertEqual(
            stream.getvalue(),
            b"actual-test-output\n",
        )

        self.assertEqual(path.read_bytes(), stream.getvalue())

    def test_commit_valid_cached_qualification(self):
        storage_class = NAMESPACE["NAMESPACE"][
            "QualificationCacheStorageTests"
        ]

        storage = storage_class("test_valid_roundtrip")
        self.addCleanup(storage.doCleanups)
        storage.setUp()

        fixture = storage.fixture
        root = storage.root

        for key, value in {
            "user.name": "Qualification Test",
            "user.email": "qualification@example.test",
            "commit.gpgsign": "false",
            "core.hooksPath": "/dev/null",
        }.items():
            fixture.git("config", key, value)

        profile = (ROOT / "qualification.toml").read_bytes()

        (root / "qualification.toml").write_bytes(profile)

        manifest = (ROOT / "tools/quality_gates/tests/fixtures/six-gate-manifest.toml").read_bytes()
        (root / "quality-gates.toml").write_bytes(manifest)

        fixture.git("add", "qualification.toml", "quality-gates.toml")
        fixture.git(
            "commit", "-qm", "Declare fixture qualification profile"
        )

        baseline = fixture.git(
            "rev-parse", "HEAD"
        ).stdout.decode().strip()

        name = "internal/framework/plan.go"

        changed = fixture.write(
            name,
            "package framework\nconst Version = 2\n",
        )

        evidence = ".git/hvc-qualification/cache-proof-test"
        directory = root / evidence

        directory.mkdir(parents=True)

        (directory / "source-revision.txt").write_text(
            baseline + "\n"
        )

        (directory / "profile.sha256").write_text(
            hashlib.sha256(
                b"qualification-profile-v2\0"
                + hashlib.sha256(profile).digest()
                + hashlib.sha256(manifest).digest()
            ).hexdigest() + "\n"
        )

        digest = hashlib.sha256(
            changed.read_bytes()
        ).hexdigest()

        (directory / "milestone.sha256").write_text(
            f"{digest}  {name}\n"
        )

        (directory / "canonical.log").write_text(
            canonical_log(cached_proof())
        )

        revision = commit_qualified(
            root,
            evidence,
            "test: qualified cached result",
        )

        self.assertNotEqual(revision, baseline)

        self.assertEqual(
            fixture.git("status", "--porcelain").stdout,
            b"",
        )


if __name__ == "__main__":
    unittest.main()
