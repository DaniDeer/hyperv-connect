"""Independent repository qualification regressions."""

import hashlib
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


sys.path.insert(
    0,
    str(Path(__file__).resolve().parents[2] / "scripts/qualification"),
)

from repository import (
    RepositoryError,
    record_identities,
    verify_baseline,
    verify_identities,
    verify_scope,
)


class QualificationRepositoryTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)

        self.git("init", "--quiet", "--initial-branch=main")

        self.write("README.md", "Baseline documentation\n")
        self.write("internal/framework/plan.go", "Original plan\n")
        self.write(".gitignore", "ignored.go\n")

        self.git("add", "--all")
        self.git("commit", "--quiet", "-m", "Initial fixture")

        self.baseline = self.git("rev-parse", "HEAD")

        self.manifest = {
            "schemaVersion": 1,
            "id": "framework-plan",
            "baseline": self.baseline,
            "commitMessage": "feat(acceptance): validate plans",
            "repetitions": 50,
            "files": [
                {
                    "path": "internal/framework/plan.go",
                    "operation": "modify",
                    "role": "implementation",
                },
                {
                    "path": "internal/framework/plan_test.go",
                    "operation": "add",
                    "role": "regression",
                },
                {
                    "path": "internal/framework/plan_boundary_test.go",
                    "operation": "add",
                    "role": "boundary",
                },
            ],
            "suites": [
                {
                    "package": "./internal/framework",
                    "red": ["TestPlanValid"],
                    "controls": [],
                    "boundary": ["TestPlanBoundary"],
                }
            ],
        }

        self.roles = {"implementation", "regression"}

    def git(self, *arguments):
        environment = os.environ.copy()
        environment["GIT_CONFIG_NOSYSTEM"] = "1"
        environment["GIT_CONFIG_GLOBAL"] = os.devnull

        return subprocess.check_output(
            [
                "git",
                "-c", "user.name=Qualification",
                "-c", "user.email=qualification@example.invalid",
                "-c", "commit.gpgsign=false",
                "-c", f"core.hooksPath={os.devnull}",
                *arguments,
            ],
            cwd=self.root,
            env=environment,
            stderr=subprocess.PIPE,
            text=True,
        ).strip()

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")
        return path

    def prepare_red_changes(self):
        self.write("internal/framework/plan.go", "RED contract\n")
        self.write("internal/framework/plan_test.go", "Regression\n")

    def test_baseline_valid(self):
        try:
            verify_baseline(self.root, self.manifest)
        except RepositoryError as error:
            self.fail(f"Valid baseline rejected: {error}")

        self.assertEqual(self.git("status", "--porcelain"), "")

    def test_baseline_dirty(self):
        self.write("README.md", "Unexpected modification\n")

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_baseline_wrong_revision(self):
        self.manifest["baseline"] = "0" * 40

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_baseline_existing_addition(self):
        self.manifest["files"][0]["operation"] = "add"

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_baseline_missing_modification(self):
        self.manifest["files"][0]["path"] = "internal/framework/missing.go"

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_scope_valid(self):
        self.prepare_red_changes()

        before = self.git("status", "--porcelain")

        try:
            verify_scope(self.root, self.manifest, self.roles)
        except RepositoryError as error:
            self.fail(f"Valid phase changes rejected: {error}")

        self.assertEqual(self.git("status", "--porcelain"), before)

    def test_scope_unauthorized_change(self):
        self.prepare_red_changes()
        self.write("README.md", "Unauthorized modification\n")

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_scope_staged_change(self):
        self.prepare_red_changes()
        self.git("add", "internal/framework/plan_test.go")

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_scope_missing_change(self):
        self.write("internal/framework/plan.go", "RED contract\n")

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_scope_deleted_file(self):
        self.prepare_red_changes()
        (self.root / "internal/framework/plan.go").unlink()

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_scope_ignored_file(self):
        self.prepare_red_changes()

        self.manifest["files"][1]["path"] = (
            "internal/framework/ignored.go"
        )

        (self.root / "internal/framework/plan_test.go").unlink()

        self.write("internal/framework/ignored.go", "Ignored file\n")

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_scope_symlink(self):
        self.prepare_red_changes()

        path = self.root / "internal/framework/plan_test.go"
        path.unlink()
        path.symlink_to(self.root / "README.md")

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_identity_valid(self):
        name = "internal/framework/plan.go"

        expected = {
            name: hashlib.sha256(
                b"Original plan\n"
            ).hexdigest(),
        }

        try:
            identities = record_identities(self.root, [name])
            self.assertEqual(identities, expected)
            verify_identities(self.root, identities)
        except RepositoryError as error:
            self.fail(f"Valid file identity rejected: {error}")

    def test_identity_changed(self):
        name = "internal/framework/plan.go"

        expected = {
            name: hashlib.sha256(
                b"Original plan\n"
            ).hexdigest(),
        }

        self.write(name, "Changed plan\n")

        with self.assertRaises(RepositoryError):
            verify_identities(self.root, expected)

    def test_identity_symlink(self):
        name = "redirected.go"

        (self.root / name).symlink_to(self.root / "README.md")

        with self.assertRaises(RepositoryError):
            record_identities(self.root, [name])


if __name__ == "__main__":
    unittest.main()
