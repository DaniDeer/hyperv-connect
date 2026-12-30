"""Boundary regressions for read-only repository qualification."""

import os
import runpy
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name("test_repository.py"))
)

from tools.qualification.repository import (
    RepositoryError,
    record_identities,
    verify_baseline,
    verify_identities,
    verify_scope,
)


class QualificationRepositoryBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationRepositoryTests"](
            "test_baseline_valid"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest
        self.roles = self.fixture.roles

    def test_complete_green_scope(self):
        self.fixture.prepare_red_changes()

        self.fixture.write(
            "internal/framework/plan_boundary_test.go",
            "Boundary regression\n",
        )

        verify_scope(
            self.root,
            self.manifest,
            self.roles | {"boundary"},
        )

    def test_premature_boundary_file(self):
        self.fixture.prepare_red_changes()

        self.fixture.write(
            "internal/framework/plan_boundary_test.go",
            "Premature boundary\n",
        )

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_empty_and_unknown_roles(self):
        for roles in (set(), {"unknown"}, ["implementation"]):
            with self.subTest(roles=roles):
                with self.assertRaises(RepositoryError):
                    verify_scope(self.root, self.manifest, roles)

    def test_assume_unchanged(self):
        self.fixture.git(
            "update-index",
            "--assume-unchanged",
            "README.md",
        )

        self.fixture.write("README.md", "Hidden modification\n")

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_skip_worktree(self):
        self.fixture.git(
            "update-index",
            "--skip-worktree",
            "README.md",
        )

        self.fixture.write("README.md", "Hidden modification\n")

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_nested_repository_directory(self):
        with self.assertRaises(RepositoryError):
            verify_baseline(
                self.root / "internal/framework",
                self.manifest,
            )

    def test_ignored_destination_before_creation(self):
        self.manifest["files"][1]["path"] = (
            "internal/framework/ignored.go"
        )

        with self.assertRaises(RepositoryError):
            verify_baseline(self.root, self.manifest)

    def test_executable_permission_change(self):
        self.fixture.prepare_red_changes()

        path = self.root / "internal/framework/plan.go"

        path.chmod(path.stat().st_mode | 0o100)

        with self.assertRaises(RepositoryError):
            verify_scope(self.root, self.manifest, self.roles)

    def test_identity_parent_symlink(self):
        redirected = self.root / "redirected"

        redirected.symlink_to(
            self.root / "internal/framework",
            target_is_directory=True,
        )

        with self.assertRaises(RepositoryError):
            record_identities(
                self.root,
                ["redirected/plan.go"],
            )

    def test_identity_special_file(self):
        path = self.root / "pipe"

        os.mkfifo(path)

        with self.assertRaises(RepositoryError):
            record_identities(self.root, ["pipe"])

    def test_identity_invalid_paths(self):
        for paths in (
            [],
            ["../outside"],
            ["README.md", "README.md"],
            [".git/config"],
            ["missing.go"],
        ):
            with self.subTest(paths=paths):
                with self.assertRaises(RepositoryError):
                    record_identities(self.root, paths)

    def test_identity_invalid_records(self):
        for identities in (
            {},
            {"README.md": None},
            {"README.md": "invalid"},
            {"README.md": "A" * 64},
        ):
            with self.subTest(identities=identities):
                with self.assertRaises(RepositoryError):
                    verify_identities(self.root, identities)

    def test_identity_multiple_files(self):
        paths = ["README.md", "internal/framework/plan.go"]

        before = self.fixture.git("status", "--porcelain")

        identities = record_identities(self.root, paths)

        self.assertEqual(set(identities), set(paths))
        verify_identities(self.root, identities)

        self.assertEqual(
            self.fixture.git("status", "--porcelain"),
            before,
        )

    def test_git_environment_isolation(self):
        previous = os.environ.get("GIT_DIR")

        try:
            os.environ["GIT_DIR"] = "/nonexistent-repository"

            verify_baseline(self.root, self.manifest)

        finally:
            if previous is None:
                os.environ.pop("GIT_DIR", None)
            else:
                os.environ["GIT_DIR"] = previous


if __name__ == "__main__":
    unittest.main()
