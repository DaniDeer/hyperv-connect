"""Independent Go race package cache identity contracts."""

import unittest
from dataclasses import replace

from tools.qualification_cache.gate_inputs import GateInputScope
from tools.qualification_cache import race_identity


PACKAGE = "example.invalid/project/internal/guest"

SCOPE = GateInputScope(
    gate_id="tests",
    script="scripts/verify-tests.sh",
    profile_identity="a" * 64,
    required_paths=(),
    excluded_roots=("internal/acceptance/framework",),
    excluded_suffixes=(".go",),
)


def entry(digest="b"):
    return {"mode": 0o644, "sha256": digest * 64}


class RaceIdentityTests(unittest.TestCase):
    def setUp(self):
        self.inventory = {
            "quality-gates.toml": entry(),
            "scripts/verify-tests.sh": entry(),
            "internal/acceptance/framework/plan.go": entry(),
            "internal/acceptance/framework/fixture.json": entry(),
            "internal/guest/guest.go": entry(),
        }

    def identity(
        self,
        *,
        package=PACKAGE,
        binary="c" * 64,
        runtime="d" * 64,
        scope=SCOPE,
    ):
        return race_identity.fingerprint_package(
            scope,
            self.inventory,
            runtime,
            package,
            binary,
        )

    def test_valid_identity(self):
        identity = self.identity()
        self.assertIsInstance(identity, str)
        self.assertRegex(identity, r"^[0-9a-f]{64}$")
        self.assertEqual(identity, self.identity())

    def test_independent_package_identity(self):
        self.assertNotEqual(
            self.identity(),
            self.identity(package=PACKAGE + "/other"),
        )

    def test_changed_binary_invalidates(self):
        self.assertNotEqual(
            self.identity(),
            self.identity(binary="e" * 64),
        )

    def test_independent_framework_source_change(self):
        before = self.identity()

        self.inventory[
            "internal/acceptance/framework/plan.go"
        ] = entry("e")

        self.assertEqual(before, self.identity())

    def test_framework_fixture_invalidates(self):
        before = self.identity()

        self.inventory[
            "internal/acceptance/framework/fixture.json"
        ] = entry("e")

        self.assertNotEqual(before, self.identity())

    def test_unqualified_go_scope_invalidates(self):
        before = self.identity()
        self.inventory["internal/guest/guest.go"] = entry("e")
        self.assertNotEqual(before, self.identity())

    def test_changed_runtime_invalidates(self):
        self.assertNotEqual(
            self.identity(),
            self.identity(runtime="e" * 64),
        )

    def test_missing_gate_script_rejected(self):
        del self.inventory["scripts/verify-tests.sh"]
        self.assertIsNone(self.identity())

    def test_invalid_binary_identity_rejected(self):
        self.assertIsNone(self.identity(binary="invalid"))

    def test_invalid_package_rejected(self):
        for package in ("", "./guest", "../guest", "x/../y"):
            with self.subTest(package=package):
                self.assertIsNone(self.identity(package=package))

    def test_unrelated_gate_rejected(self):
        self.assertIsNone(
            self.identity(
                scope=replace(SCOPE, gate_id="other")
            )
        )
