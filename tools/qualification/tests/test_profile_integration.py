"""Independent baseline-bound qualification integration regressions."""

import hashlib
import json
import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path

from tools.qualification.commit import CommitError, commit_qualified
from tools.qualification.finalize import (
    FinalizationError,
    finalize_qualification,
)
from tools.qualification.phases import (
    PhaseError,
    qualify_phase,
    start_qualification,
)
from tools.qualification.push import PushError, push_qualified


DIRECTORY = Path(__file__).resolve().parent

repository_fixtures = runpy.run_path(
    str(DIRECTORY / "test_repository.py")
)

runner_fixtures = runpy.run_path(
    str(DIRECTORY / "test_test_runner.py")
)

STANDARD_GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)

CUSTOM_GATES = ("formatting", "tests", "security")


def profile(
    directory="hvc-qualification",
    gates=STANDARD_GATES,
    fresh=("just", "fresh"),
    cached=(),
):
    return (
        "schema_version = 1\n"
        f"evidence_directory = {json.dumps(directory)}\n"
        "go_test_timeout_seconds = 17\n"
        "go_process_timeout_seconds = 29\n"
        f"gates = {json.dumps(list(gates))}\n"
        f"fresh_command = {json.dumps(list(fresh))}\n"
        f"cached_command = {json.dumps(list(cached))}\n"
    )


class QualificationProfileIntegrationTests(unittest.TestCase):
    def setUp(self):
        self.fixture = repository_fixtures[
            "QualificationRepositoryTests"
        ]("test_baseline_valid")

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest

        self.manifest["suites"][0]["controls"] = [
            "TestPlanInvalid",
        ]

        self.fixture.git("config", "user.name", "Qualification")
        self.fixture.git(
            "config",
            "user.email",
            "qualification@example.invalid",
        )
        self.fixture.git("config", "commit.gpgsign", "false")
        self.fixture.git("config", "core.hooksPath", "/dev/null")

        self.calls = []
        self.final_calls = []
        self.phase = "red"
        self.gates = STANDARD_GATES

    def start(self, content=None, *, missing=False, change=False):
        if not missing:
            self.content = profile() if content is None else content

            self.fixture.write(
                "qualification.toml",
                self.content,
            )

            self.fixture.git("add", "qualification.toml")

            self.fixture.git(
                "commit",
                "--quiet",
                "-m",
                "Declare fixture qualification profile",
            )

            self.fixture.baseline = self.fixture.git(
                "rev-parse",
                "HEAD",
            )

            self.manifest["baseline"] = self.fixture.baseline

        if change:
            self.manifest["files"].append({
                "path": "qualification.toml",
                "operation": "modify",
                "role": "documentation",
            })

        self.manifest_path = self.root / ".git/milestone.json"

        self.manifest_path.write_text(
            json.dumps(self.manifest),
            encoding="utf-8",
        )

        self.evidence = start_qualification(
            self.root,
            self.manifest_path,
        )

        self.directory = self.root / self.evidence

        self.identity = self.directory / "profile.sha256"

    def run_phase(self, command, **kwargs):
        self.calls.append((list(command), kwargs))

        results = [
            (
                "TestPlanValid",
                "fail" if self.phase == "red" else "pass",
            ),
            ("TestPlanInvalid", "pass"),
        ]

        if self.phase == "boundary":
            results.append(("TestPlanBoundary", "pass"))

        payload = runner_fixtures["output"](
            results,
            package_result=(
                "fail" if self.phase == "red" else "pass"
            ),
            repetitions=(
                self.manifest["repetitions"]
                if self.phase == "boundary" else 1
            ),
        )

        return subprocess.CompletedProcess(
            command,
            1 if self.phase == "red" else 0,
            stdout=payload,
            stderr="",
        )

    def execute(self, phase):
        self.phase = phase

        try:
            return qualify_phase(
                self.root,
                self.evidence,
                phase,
                run=self.run_phase,
            )
        except PhaseError as error:
            self.fail(f"Valid phase rejected: {error}")

    def prepare(self):
        self.fixture.prepare_red_changes()
        self.execute("red")

        self.fixture.write(
            "internal/framework/plan.go",
            "GREEN implementation\n",
        )

        self.execute("green")

        self.fixture.write(
            "internal/framework/plan_boundary_test.go",
            "Boundary regression\n",
        )

        self.execute("boundary")

    def run_final(self, root, command, log_path):
        self.final_calls.append(list(command))

        transcript = "".join(
            f"PASS: verify-{gate}.sh (1s)\n"
            for gate in self.gates
        )

        transcript += (
            f"All {len(self.gates)} quality gates "
            f"passed in {len(self.gates)}s.\n"
        )

        log_path.write_text(
            transcript,
            encoding="utf-8",
        )

        return 0

    def finalize(self):
        try:
            return finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_final,
            )
        except FinalizationError as error:
            self.fail(f"Valid finalization rejected: {error}")

    def create_remote(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)

        remote = Path(directory.name) / "remote.git"

        self.fixture.git("init", "--quiet", "--bare", str(remote))
        self.fixture.git("remote", "add", "origin", str(remote))
        self.fixture.git("push", "--quiet", "-u", "origin", "main")

        return remote

    def test_session_uses_declared_evidence_directory(self):
        self.start(profile(directory="example-qualification"))

        self.assertEqual(
            self.directory.parent,
            self.root / ".git/example-qualification",
        )

    def test_session_records_baseline_profile_identity(self):
        self.start()

        expected = hashlib.sha256(
            self.content.encode("utf-8")
        ).hexdigest()

        self.assertTrue(self.identity.is_file())

        self.assertEqual(
            self.identity.read_text(),
            expected + "\n",
        )

    def test_missing_baseline_profile_rejected(self):
        with self.assertRaises(PhaseError):
            self.start(missing=True)

    def test_phase_uses_declared_timeouts(self):
        self.start()
        self.fixture.prepare_red_changes()
        self.execute("red")

        self.assertEqual(len(self.calls), 1)

        command, parameters = self.calls[0]

        self.assertIn("-timeout=17s", command)
        self.assertEqual(parameters["timeout"], 29)

    def test_phase_rejects_missing_profile_receipt(self):
        self.start()
        self.identity.unlink(missing_ok=True)

        self.fixture.prepare_red_changes()

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.evidence,
                "red",
                run=self.run_phase,
            )

        self.assertEqual(self.calls, [])

    def test_phase_rejects_changed_profile_receipt(self):
        self.start()

        self.identity.write_text("0" * 64 + "\n")

        self.fixture.prepare_red_changes()

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.evidence,
                "red",
                run=self.run_phase,
            )

        self.assertEqual(self.calls, [])

    def test_finalization_uses_declared_command_and_gates(self):
        self.start(profile(gates=CUSTOM_GATES))
        self.gates = CUSTOM_GATES

        self.prepare()
        self.finalize()

        self.assertEqual(
            self.final_calls,
            [["just", "fresh"]],
        )

    def test_disabled_cache_rejects_before_execution(self):
        self.start()
        self.prepare()

        with self.assertRaises(FinalizationError):
            finalize_qualification(
                self.root,
                self.evidence,
                run=self.run_final,
                cached=True,
            )

        self.assertEqual(self.final_calls, [])

    def test_commit_requires_profile_receipt(self):
        self.start()
        self.prepare()
        self.finalize()

        self.identity.unlink(missing_ok=True)

        baseline = self.fixture.baseline
        before = self.fixture.git("status", "--porcelain")

        with self.assertRaises(CommitError):
            commit_qualified(
                self.root,
                self.evidence,
                self.manifest["commitMessage"],
            )

        self.assertEqual(
            self.fixture.git("rev-parse", "HEAD"),
            baseline,
        )

        self.assertEqual(
            self.fixture.git("status", "--porcelain"),
            before,
        )

    def test_push_requires_profile_receipt(self):
        self.start()
        remote = self.create_remote()

        self.prepare()
        self.finalize()

        commit_qualified(
            self.root,
            self.evidence,
            self.manifest["commitMessage"],
        )

        self.identity.unlink(missing_ok=True)

        with self.assertRaises(PushError):
            push_qualified(self.root, self.evidence)

        self.assertEqual(
            self.fixture.git(
                "--git-dir",
                str(remote),
                "rev-parse",
                "refs/heads/main",
            ),
            self.fixture.baseline,
        )

    def test_baseline_profile_through_publication(self):
        self.start(
            profile(gates=CUSTOM_GATES),
            change=True,
        )

        remote = self.create_remote()
        self.gates = CUSTOM_GATES

        self.prepare()

        self.fixture.write(
            "qualification.toml",
            profile(
                directory="next-qualification",
                fresh=("just", "future"),
            ),
        )

        self.finalize()

        self.assertEqual(
            self.final_calls,
            [["just", "fresh"]],
        )

        revision = commit_qualified(
            self.root,
            self.evidence,
            self.manifest["commitMessage"],
        )

        published = push_qualified(
            self.root,
            self.evidence,
        )

        self.assertEqual(published, revision)

        self.assertEqual(
            self.fixture.git(
                "--git-dir",
                str(remote),
                "rev-parse",
                "refs/heads/main",
            ),
            revision,
        )


if __name__ == "__main__":
    unittest.main()
