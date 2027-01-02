"""Race package key acquisition regressions."""

import unittest
from unittest.mock import patch

from tools.qualification_cache.config import decode_profile
from tools.qualification_cache.race_keys import acquire_package_keys

from test_race_config import DECLARED, PACKAGE


MODULE = "tools.qualification_cache.race_keys"
SCRIPT = "scripts/verify-tests.sh"

PROFILE = decode_profile(DECLARED)
DECLARATION = PROFILE.gates[0]

INVENTORY = {
    SCRIPT: {"mode": 0o755, "sha256": "a" * 64},
    "quality-gates.toml": {"mode": 0o644, "sha256": "b" * 64},
    "flake.lock": {"mode": 0o644, "sha256": "c" * 64},
}


class RaceKeyTests(unittest.TestCase):

    def setUp(self):
        patches = {
            "_repository": ".",
            "_cache_declaration": (PROFILE, DECLARATION),
            "_runtime_identity": "d" * 64,
            "gate_source_inventory": INVENTORY,
            "acquire_binary_identity": "e" * 64,
        }

        for name, result in patches.items():
            mock = patch(f"{MODULE}.{name}", return_value=result)
            setattr(self, name, mock.start())
            self.addCleanup(mock.stop)

    def test_declared_package_acquisition(self):
        keys = acquire_package_keys(".")
        self.assertEqual(set(keys), {PACKAGE})
        self.assertRegex(keys[PACKAGE], r"^[0-9a-f]{64}$")
        self.acquire_binary_identity.assert_called_once_with(".", PACKAGE)

    def test_changed_binary_invalidates(self):
        original = acquire_package_keys(".")
        self.acquire_binary_identity.return_value = "f" * 64

        changed = acquire_package_keys(".")

        self.assertNotEqual(original, changed)

    def test_unavailable_runtime(self):
        self._runtime_identity.return_value = None
        self.assertEqual(acquire_package_keys("."), {})
        self.acquire_binary_identity.assert_not_called()

    def test_missing_inventory(self):
        self.gate_source_inventory.return_value = None
        self.assertEqual(acquire_package_keys("."), {})
        self.acquire_binary_identity.assert_not_called()

    def test_missing_binary(self):
        self.acquire_binary_identity.return_value = None
        self.assertEqual(acquire_package_keys("."), {})

    def test_undeclared_policy(self):
        self._cache_declaration.return_value = None
        self.assertEqual(acquire_package_keys("."), {})
        self.acquire_binary_identity.assert_not_called()
