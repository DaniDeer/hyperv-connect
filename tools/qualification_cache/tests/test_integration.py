"""Independent canonical qualification cache integration regressions."""

import hashlib
import inspect
import io
import os
import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


from tools.qualification_cache.execution import TestGateResult
from tools.qualification_cache.gate import emit_result
from tools.qualification.commit import CommitError, _verify_canonical_evidence
from tools.qualification.config import decode_profile
from tools.quality_gates.contract import decode_manifest
from tools.qualification.finalize import finalize_qualification


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "test_storage.py"
        )
    )
)

LEGACY_MANIFEST = ROOT / "tools/quality_gates/tests/fixtures/six-gate-manifest.toml"

PROFILE = decode_profile(
    (ROOT / "qualification.toml").read_bytes(),
    load_gates=lambda: decode_manifest(
        LEGACY_MANIFEST.read_bytes()
    ),
)
GATES = PROFILE.gates

KEY = NAMESPACE["KEY"]
SUCCESS_LOG = NAMESPACE["SUCCESS_LOG"]

CACHED_START = "=== Cached Go test evidence ==="


def cached_proof(log=SUCCESS_LOG):
    digest = hashlib.sha256(log.encode()).hexdigest()

    return (
        CACHED_START + "\n"
        + log + "\n"
        + f"CACHED: verify-tests.sh (input={KEY} log={digest})\n"
    )


def canonical_log(test_evidence=None):
    records = []

    for gate in GATES:
        if gate == "tests" and test_evidence is not None:
            records.append(test_evidence)
        else:
            records.append(f"PASS: verify-{gate}.sh (1s)\n")

    records.append("All 6 quality gates passed in 6s.\n")

    return "".join(records)


class QualificationCacheIntegrationTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)

    def verify_evidence(self, content):
        (self.root / "canonical.log").write_text(content)

        _verify_canonical_evidence(self.root, PROFILE)

    def test_fresh_canonical_evidence(self):
        self.verify_evidence(canonical_log())

    def test_cached_canonical_evidence(self):
        try:
            self.verify_evidence(
                canonical_log(cached_proof())
            )

        except CommitError as error:
            self.fail(str(error))

    def test_tampered_cached_log(self):
        proof = cached_proof().replace("95.0%", "99.0%")

        with self.assertRaises(CommitError):
            self.verify_evidence(canonical_log(proof))

    def test_cached_non_test_gate_not_accepted(self):
        proof = cached_proof().replace(
            "CACHED: verify-tests.sh",
            "CACHED: verify-security.sh",
        )

        with self.assertRaises(CommitError):
            self.verify_evidence(canonical_log(proof))

    def test_orphaned_cache_proof_not_accepted(self):
        content = canonical_log() + cached_proof()

        with self.assertRaises(CommitError):
            self.verify_evidence(content)

    def test_duplicate_cache_proof_not_accepted(self):
        with self.assertRaises(CommitError):
            self.verify_evidence(
                canonical_log(cached_proof() + cached_proof())
            )

    def test_executed_gate_output(self):
        stream = io.StringIO()

        result = TestGateResult(0, "executed", KEY, True)

        status = emit_result(result, SUCCESS_LOG, 3, stream)

        self.assertEqual(status, 0)
        self.assertIn(SUCCESS_LOG, stream.getvalue())
        self.assertIn(
            "PASS: verify-tests.sh (3s)\n",
            stream.getvalue(),
        )

    def test_cached_gate_output(self):
        stream = io.StringIO()

        result = TestGateResult(0, "cached", KEY, False)

        status = emit_result(result, SUCCESS_LOG, 1, stream)

        self.assertEqual(status, 0)
        self.assertEqual(stream.getvalue(), cached_proof())

    def test_failed_gate_output(self):
        stream = io.StringIO()

        result = TestGateResult(7, "executed", KEY, False)

        status = emit_result(result, "FAIL\n", 1, stream)

        self.assertEqual(status, 7)
        self.assertIn("FAIL\n", stream.getvalue())
        self.assertNotIn("PASS:", stream.getvalue())
        self.assertNotIn("CACHED:", stream.getvalue())

    def write(self, name, content, executable=False):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

        if executable:
            path.chmod(0o755)

    def run_canonical(self, *arguments, cached=False):
        self.write(
            "scripts/verify-all.sh",
            (ROOT / "scripts/verify-all.sh").read_text(),
        )

        for name in (
            "scripts/lib/quality-gates.sh",
            "quality-gates.toml",
            "tools/quality_gates/__init__.py",
            "tools/quality_gates/contract.py",
            "tools/quality_gates/manifest.py",
            "tools/quality_gates/plan.py",
            "tools/qualification_cache/verify-all.sh",
        ):
            origin = (
                LEGACY_MANIFEST
                if name == "quality-gates.toml"
                else ROOT / name
            )
            self.write(name, origin.read_text())

        for gate in GATES:
            self.write(
                f"scripts/verify-{gate}.sh",
                f"#!/usr/bin/env bash\necho gate-{gate}\n",
                executable=True,
            )

        self.write(
            "tools/qualification_cache/gate.py",
            'print("cache-wrapper")\n',
        )

        self.write(
            "bin/go",
            "#!/usr/bin/env bash\n"
            'case "$*" in\n'
            '  "env GOVERSION") echo go1.26.12 ;;\n'
            '  "env CGO_ENABLED") echo 1 ;;\n'
            "  *) exit 99 ;;\n"
            "esac\n",
            executable=True,
        )

        environment = dict(os.environ)

        environment["PATH"] = (
            str(self.root / "bin")
            + os.pathsep
            + environment["PATH"]
        )

        script = (
            "tools/qualification_cache/verify-all.sh"
            if cached
            else "scripts/verify-all.sh"
        )

        return subprocess.run(
            ["bash", script, *arguments],
            cwd=self.root,
            env=environment,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_canonical_fresh_execution(self):
        result = self.run_canonical()

        self.assertEqual(result.returncode, 0)

        for gate in GATES:
            self.assertIn(f"gate-{gate}\n", result.stdout)

        self.assertNotIn("cache-wrapper", result.stdout)

    def test_explicit_canonical_local_cache(self):
        result = self.run_canonical(cached=True)

        self.assertEqual(result.returncode, 0)
        self.assertIn("cache-wrapper", result.stdout)
        self.assertNotIn("gate-tests\n", result.stdout)

        for gate in GATES:
            if gate != "tests":
                self.assertIn(f"gate-{gate}\n", result.stdout)

    def test_unknown_canonical_argument(self):
        result = self.run_canonical("--unknown")

        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("gate-tests\n", result.stdout)

    def test_cached_just_recipe(self):
        justfile = (ROOT / "justfile").read_text()

        self.assertIn(
            "qualification-final-cached evidence:",
            justfile,
        )

    def test_cached_finalization_option(self):
        parameters = inspect.signature(
            finalize_qualification
        ).parameters

        self.assertIn("cached", parameters)


if __name__ == "__main__":
    unittest.main()
