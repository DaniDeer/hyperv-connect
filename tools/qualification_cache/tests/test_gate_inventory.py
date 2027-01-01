"""Independent granular gate source inventory regressions."""

import hashlib
import unittest

import test_inputs as fixtures

from tools.qualification_cache.gate_inputs import (
    GateInputScope,
    fingerprint_gate,
)
from tools.qualification_cache.inputs import gate_source_inventory


class GateSourceInventoryTests(unittest.TestCase):

    def setUp(self):
        fixture = fixtures.QualificationCacheInputsTests(
            "test_valid_fingerprint",
        )

        self.addCleanup(fixture.doCleanups)
        fixture.setUp()

        self.fixture = fixture
        self.root = fixture.root

    def inventory(self):
        result = gate_source_inventory(self.root)

        self.assertIsInstance(result, dict)
        return result

    def test_complete_inventory(self):
        inventory = self.inventory()

        for path in (
            "go.mod",
            "internal/framework/plan.go",
            "internal/framework/testdata/input.txt",
            "scripts/verify-tests.sh",
            "tools/qualification/phases.py",
            "tests/infrastructure/phases-test.py",
        ):
            with self.subTest(path=path):
                self.assertIn(path, inventory)

    def test_tooling_changes_invalidate_inventory(self):
        original = self.inventory()

        self.fixture.write(
            "tools/qualification/phases.py",
            "# modified developer tooling\n",
        )

        self.assertNotEqual(
            original,
            self.inventory(),
        )

    def test_inventory_without_go_prerequisites(self):
        (self.root / "go.mod").unlink()
        (self.root / "scripts/verify-tests.sh").unlink()

        inventory = self.inventory()

        self.assertNotIn("go.mod", inventory)
        self.assertNotIn("scripts/verify-tests.sh", inventory)

        self.assertIn(
            "tools/qualification/phases.py",
            inventory,
        )

    def test_generated_coverage_outputs_are_excluded(self):
        original = self.inventory()

        self.fixture.write(
            "dist/coverage/coverage.out",
            "generated coverage",
        )

        self.fixture.write(
            "dist/coverage/summary.txt",
            "generated summary",
        )

        self.assertEqual(original, self.inventory())

    def test_scoped_fingerprint_from_repository(self):
        self.fixture.write(
            "quality-gates.toml",
            "schema_version = 1\n",
        )

        scope = GateInputScope(
            gate_id="example-gate",
            script="scripts/verify-tests.sh",
            profile_identity=hashlib.sha256(
                b"example profile",
            ).hexdigest(),
            required_paths=("quality-gates.toml",),
            excluded_roots=("internal/framework",),
            excluded_suffixes=(".go",),
        )

        runtime = hashlib.sha256(
            b"example runtime",
        ).hexdigest()

        def key():
            result = fingerprint_gate(
                scope,
                self.inventory(),
                runtime,
            )

            self.assertIsInstance(result, str)
            return result

        original = key()

        self.fixture.write(
            "internal/framework/plan.go",
            "package framework\nconst Changed = true\n",
        )

        self.assertEqual(original, key())

        self.fixture.write(
            "internal/framework/testdata/input.txt",
            "changed fixture",
        )

        self.assertNotEqual(original, key())

    def test_unknown_ignored_input_rejected(self):
        self.fixture.write(
            "local-input.txt",
            "unknown ignored input",
        )

        self.assertIsNone(
            gate_source_inventory(self.root),
        )

    def test_hidden_index_entry_rejected(self):
        self.fixture.git(
            "update-index",
            "--assume-unchanged",
            "go.mod",
        )

        self.assertIsNone(
            gate_source_inventory(self.root),
        )

    def test_untracked_symlink_rejected(self):
        (self.root / "untracked-link").symlink_to(
            self.root / "go.mod",
        )

        self.assertIsNone(
            gate_source_inventory(self.root),
        )


if __name__ == "__main__":
    unittest.main()
