"""Unified cache profile and authoritative gate binding regressions."""

import hashlib
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from tools.qualification_cache import gate_execution
from tools.qualification_cache.config import (
    CacheProfileError,
    load_profile,
)


KEY = "a" * 64
GATE = "infrastructure-shell"
SCRIPT = "scripts/verify-shell.sh"

LEGACY = b"""
schema_version = 1
artifact_prefix = "example"
cache_directory = "example-qualification-cache"
coverage_directory = "reports/coverage"
blocked_environment_prefixes = ["EXAMPLE_"]
retained_ignored_roots = []
distribution_roots = []
"""

UNIFIED = LEGACY.replace(
    b"schema_version = 1",
    b"schema_version = 2",
) + b"""
[[gates]]
id = "infrastructure-shell"
required_paths = []
excluded_roots = ["internal"]
excluded_suffixes = [".go"]
runtime_tools = ["bash", "git", "python3", "shellcheck"]
"""

MANIFEST = """
schema_version = 1

[[gates]]
id = "infrastructure-shell"
package = "infrastructure"
script = "scripts/verify-shell.sh"
cache = "local"
"""


class UnifiedCacheProfileTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)

        self.profile = self.root / "qualification-cache.toml"
        self.manifest = self.root / "quality-gates.toml"

        self.profile.write_bytes(UNIFIED)
        self.manifest.write_text(MANIFEST)

    def test_unified_profile(self):
        profile = load_profile(self.root)

        self.assertEqual(profile.schema_version, 2)
        self.assertEqual(len(profile.gates), 1)
        self.assertEqual(profile.gates[0].gate_id, GATE)
        self.assertEqual(
            profile.identity,
            hashlib.sha256(UNIFIED).hexdigest(),
        )

    def test_legacy_profile_has_no_generic_gates(self):
        self.profile.write_bytes(LEGACY)

        self.assertEqual(
            load_profile(self.root).gates,
            (),
        )

    def test_redundant_script_rejected(self):
        self.profile.write_bytes(
            UNIFIED + b'script = "scripts/verify-shell.sh"\n'
        )

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def key(self, script=SCRIPT):
        with (
            patch.object(
                gate_execution,
                "gate_source_inventory",
                return_value={},
            ),
            patch.object(
                gate_execution,
                "gate_runtime_identity",
                return_value="b" * 64,
            ),
            patch.object(
                gate_execution,
                "fingerprint_gate",
                return_value=KEY,
            ) as fingerprint,
        ):
            key = gate_execution.acquire_gate_key(
                self.root, GATE, script
            )

            if key is not None:
                scope = fingerprint.call_args.args[0]

                self.assertEqual(scope.script, SCRIPT)
                self.assertEqual(scope.gate_id, GATE)

            return key

    def test_script_acquired_from_authoritative_manifest(self):
        self.assertEqual(self.key(), KEY)

    def test_never_policy_disables_cache(self):
        self.manifest.write_text(
            MANIFEST.replace(
                'cache = "local"',
                'cache = "never"',
            )
        )

        self.assertIsNone(self.key())

    def test_different_script_rejected(self):
        self.assertIsNone(
            self.key("scripts/different.sh")
        )

    def test_missing_manifest_disables_cache(self):
        self.manifest.unlink()
        self.assertIsNone(self.key())

    def test_unified_profile_invalid_scope_rejected(self):
        self.profile.write_bytes(
            UNIFIED.replace(b'[".go"]', b"[]")
        )

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)


if __name__ == "__main__":
    unittest.main()
