"""Supplementary conservative cache identity boundaries."""

import runpy
import unittest
from pathlib import Path


FIXTURE = Path(__file__).with_name(
    "qualification-cache-inputs-test.py"
)

FIXTURE_NAMESPACE = runpy.run_path(str(FIXTURE))


class QualificationCacheInputsBoundaryTests(unittest.TestCase):

    def setUp(self):
        fixture = FIXTURE_NAMESPACE["QualificationCacheInputsTests"]
        self.fixture = fixture("test_valid_fingerprint")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.write = self.fixture.write
        self.observe = self.fixture.observe
        self.key = self.fixture.key

    def test_unknown_external_execution_setting(self):
        self.fixture.environment["HVC_EXTERNAL_TEST"] = "1"

        self.assertIsNone(self.observe())

    def test_diagnostic_child_environment(self):
        self.fixture.environment[
            "HVCONNECT_TEST_PROCESS_DIAGNOSTICS"
        ] = "1"

        self.assertIsNone(self.observe())

    def test_incomplete_toolchain_identity(self):
        del self.fixture.toolchain["compiler"]

        self.assertIsNone(self.observe())

    def test_invalid_environment_value(self):
        self.fixture.environment["LANG"] = 1

        self.assertIsNone(self.observe())

    def test_environment_order_independence(self):
        original = self.key()

        self.fixture.environment = dict(
            reversed(
                tuple(self.fixture.environment.items())
            )
        )

        self.assertEqual(original, self.key())

    def test_cache_implementation_changes(self):
        original = self.key()

        self.write(
            "scripts/qualification/cache_inputs.py",
            "# cache implementation\n",
        )

        self.assertNotEqual(original, self.key())

    def test_go_in_tooling_scope(self):
        self.write(
            "scripts/qualification/example.go",
            "package qualification\n",
        )

        original = self.key()

        self.write(
            "scripts/qualification/phases.py",
            "# changed tooling input\n",
        )

        self.assertNotEqual(original, self.key())

    def test_ignored_workspace_definition(self):
        self.write("dist/example/go.work", "go 1.26\n")

        self.assertIsNone(self.observe())

    def test_unknown_distribution_artifact(self):
        self.write("dist/unknown-input.txt", "external")

        self.assertIsNone(self.observe())

    def test_generated_output_symlink(self):
        path = self.root / "site/index.html"
        path.parent.mkdir()
        path.symlink_to(self.root / "go.mod")

        self.assertIsNone(self.observe())

    def test_tooling_symlink(self):
        path = self.root / "scripts/qualification/phases.py"
        path.unlink()
        path.symlink_to(self.root / "go.mod")

        self.assertIsNone(self.observe())

    def test_missing_canonical_gate(self):
        (self.root / "scripts/verify-tests.sh").unlink()

        self.assertIsNone(self.observe())

    def test_qualified_package_archive(self):
        original = self.key()

        self.write(
            "dist/hyperv-connect-acceptance-1234567.tar.gz",
            "previous archive",
        )

        self.assertEqual(original, self.key())

    def test_skip_worktree_index_entry(self):
        self.fixture.git(
            "update-index",
            "--skip-worktree",
            "internal/framework/plan.go",
        )

        self.assertIsNone(self.observe())

    def test_retained_experiment_distribution(self):
        ignore = self.root / ".gitignore"

        with ignore.open("a") as stream:
            stream.write("/experiments/**/dist/" + chr(10))

        original = self.key()

        path = "experiments/tap-networking/dist/tap-test-host.exe"

        self.write(path, "experiment binary")
        self.fixture.git("check-ignore", "--", path)

        added = self.key()

        self.assertNotEqual(original, added)

        self.write(path, "modified experiment binary")

        self.assertNotEqual(added, self.key())


if __name__ == "__main__":
    unittest.main()
