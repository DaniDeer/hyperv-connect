"""Independent granular quality gate fingerprint regressions."""

import hashlib
import unittest
from dataclasses import replace

from tools.qualification_cache.gate_inputs import (
    GateInputScope,
    fingerprint_gate,
)


SCRIPT = "tools/quality_gates/infrastructure/shell/verify.sh"
SOURCE = "internal/framework/plan.go"
FIXTURE = "internal/framework/fixture.json"
OUTSIDE = "tests/acceptance/example.go"
SHELL = "internal/framework/setup.sh"


def digest(value):
    return hashlib.sha256(value.encode()).hexdigest()


def identity(value, mode=0o644):
    return {
        "mode": mode,
        "sha256": digest(value),
    }


class GateInputFingerprintTests(unittest.TestCase):

    def setUp(self):
        self.scope = GateInputScope(
            gate_id="infrastructure-shell",
            script=SCRIPT,
            profile_identity=digest("profile"),
            required_paths=("quality-gates.toml",),
            excluded_roots=("cmd", "internal"),
            excluded_suffixes=(".go",),
        )

        self.runtime = digest("runtime")

        self.inventory = {
            SCRIPT: identity("gate", 0o755),
            "quality-gates.toml": identity("manifest"),
            SOURCE: identity("source"),
            FIXTURE: identity("fixture"),
            OUTSIDE: identity("outside"),
            SHELL: identity("shell"),
        }

    def key(self):
        result = fingerprint_gate(
            self.scope,
            self.inventory,
            self.runtime,
        )

        self.assertIsInstance(result, str)
        self.assertRegex(result, r"^[0-9a-f]{64}$")

        return result

    def test_valid_fingerprint(self):
        self.key()

    def test_inventory_order_independent(self):
        original = self.key()

        self.inventory = dict(
            reversed(tuple(self.inventory.items())),
        )

        self.assertEqual(original, self.key())

    def test_excluded_source_change(self):
        original = self.key()

        self.inventory[SOURCE] = identity("changed")

        self.assertEqual(original, self.key())

    def test_excluded_source_addition_and_removal(self):
        original = self.key()

        self.inventory["internal/new.go"] = identity("new")

        self.assertEqual(original, self.key())

        del self.inventory[SOURCE]

        self.assertEqual(original, self.key())

    def test_other_suffix_inside_excluded_root(self):
        original = self.key()

        self.inventory[FIXTURE] = identity("changed fixture")

        self.assertNotEqual(original, self.key())

    def test_matching_suffix_outside_excluded_root(self):
        original = self.key()

        self.inventory[OUTSIDE] = identity("changed outside")

        self.assertNotEqual(original, self.key())

    def test_shell_inside_excluded_root(self):
        original = self.key()

        self.inventory[SHELL] = identity("changed shell")

        self.assertNotEqual(original, self.key())

    def test_required_path_overrides_exclusion(self):
        self.scope = replace(
            self.scope,
            required_paths=("quality-gates.toml", SOURCE),
        )

        original = self.key()

        self.inventory[SOURCE] = identity("changed required")

        self.assertNotEqual(original, self.key())

    def test_changed_gate_script(self):
        original = self.key()

        self.inventory[SCRIPT] = identity(
            "changed gate",
            0o755,
        )

        self.assertNotEqual(original, self.key())

    def test_changed_runtime(self):
        original = self.key()

        self.runtime = digest("changed runtime")

        self.assertNotEqual(original, self.key())

    def test_changed_profile(self):
        original = self.key()

        self.scope = replace(
            self.scope,
            profile_identity=digest("changed profile"),
        )

        self.assertNotEqual(original, self.key())

    def test_changed_permissions(self):
        original = self.key()

        self.inventory[SHELL]["mode"] = 0o755

        self.assertNotEqual(original, self.key())

    def test_default_scope_includes_everything(self):
        self.scope = replace(
            self.scope,
            excluded_roots=(),
            excluded_suffixes=(),
        )

        original = self.key()

        self.inventory[SOURCE] = identity("changed source")

        self.assertNotEqual(original, self.key())

    def test_gate_identity_isolated(self):
        original = self.key()

        self.scope = replace(
            self.scope,
            gate_id="another-gate",
        )

        self.assertNotEqual(original, self.key())

    def test_invalid_inventory_rejected(self):
        candidates = (
            None,
            [],
            {"../outside.go": identity("outside")},
            {"/absolute": identity("absolute")},
            {".git/config": identity("metadata")},
            {SOURCE: {"mode": 0o644, "sha256": "invalid"}},
            {SOURCE: {"mode": True, "sha256": digest("source")}},
        )

        for inventory in candidates:
            with self.subTest(inventory=inventory):
                self.assertIsNone(
                    fingerprint_gate(
                        self.scope,
                        inventory,
                        self.runtime,
                    ),
                )

    def test_missing_required_path_rejected(self):
        for path in (SCRIPT, "quality-gates.toml"):
            with self.subTest(path=path):
                inventory = dict(self.inventory)
                del inventory[path]

                self.assertIsNone(
                    fingerprint_gate(
                        self.scope,
                        inventory,
                        self.runtime,
                    ),
                )

    def test_invalid_runtime_rejected(self):
        for runtime in (None, "", "invalid", 42):
            with self.subTest(runtime=runtime):
                self.assertIsNone(
                    fingerprint_gate(
                        self.scope,
                        self.inventory,
                        runtime,
                    ),
                )

    def test_invalid_scope_rejected(self):
        candidates = (
            None,
            replace(self.scope, gate_id=""),
            replace(self.scope, script="../verify.sh"),
            replace(self.scope, profile_identity="invalid"),
            replace(self.scope, excluded_roots=("../",)),
            replace(self.scope, excluded_suffixes=("*",)),
            replace(self.scope, excluded_roots=()),
            replace(self.scope, excluded_suffixes=()),
            replace(self.scope, required_paths=("../outside",)),
        )

        for scope in candidates:
            with self.subTest(scope=scope):
                self.assertIsNone(
                    fingerprint_gate(
                        scope,
                        self.inventory,
                        self.runtime,
                    ),
                )


if __name__ == "__main__":
    unittest.main()
