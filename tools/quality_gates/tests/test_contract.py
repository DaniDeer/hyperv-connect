"""Independent declarative quality gate contract regressions."""

import hashlib
import unittest
from dataclasses import FrozenInstanceError

from tools.quality_gates.contract import (
    GateManifestError,
    decode_manifest,
)


VALID = b"""
schema_version = 1

[[gates]]
id = "infrastructure-nix"
package = "infrastructure"
script = "tools/quality_gates/infrastructure/verify-nix.sh"
cache = "local"

[[gates]]
id = "product-tests"
package = "product"
script = "tools/quality_gates/product/verify-tests.sh"
cache = "never"
"""


class GateManifestTests(unittest.TestCase):

    def manifest(self, content=VALID):
        try:
            return decode_manifest(content)
        except GateManifestError as error:
            self.fail(f"Valid manifest rejected: {error}")

    def test_valid_manifest(self):
        manifest = self.manifest()

        self.assertEqual(manifest.schema_version, 1)
        self.assertEqual(len(manifest.gates), 2)

        gate = manifest.gates[0]

        self.assertEqual(gate.id, "infrastructure-nix")
        self.assertEqual(gate.package, "infrastructure")
        self.assertEqual(
            gate.script,
            "tools/quality_gates/infrastructure/verify-nix.sh",
        )
        self.assertEqual(gate.cache, "local")
        self.assertEqual(manifest.gates[1].cache, "never")

    def test_declared_gate_order(self):
        manifest = self.manifest()

        self.assertEqual(
            tuple(gate.id for gate in manifest.gates),
            ("infrastructure-nix", "product-tests"),
        )

    def test_exact_manifest_identity(self):
        original = self.manifest()
        changed_content = VALID + b"\n# Documentation\n"
        changed = self.manifest(changed_content)

        self.assertEqual(
            original.identity,
            hashlib.sha256(VALID).hexdigest(),
        )
        self.assertEqual(
            changed.identity,
            hashlib.sha256(changed_content).hexdigest(),
        )
        self.assertNotEqual(
            original.identity,
            changed.identity,
        )
        self.assertEqual(original.gates, changed.gates)

    def test_immutable_manifest(self):
        manifest = self.manifest()

        self.assertIsInstance(manifest.gates, tuple)

        with self.assertRaises(FrozenInstanceError):
            manifest.schema_version = 2

        with self.assertRaises(FrozenInstanceError):
            manifest.gates[0].cache = "never"

    def test_invalid_schema_version(self):
        for value in (b"0", b"2", b"true", b'"1"'):
            with self.subTest(value=value):
                content = VALID.replace(
                    b"schema_version = 1",
                    b"schema_version = " + value,
                )

                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_empty_gate_selection(self):
        with self.assertRaises(GateManifestError):
            decode_manifest(
                b"schema_version = 1\ngates = []\n"
            )

    def test_duplicate_gate_identity(self):
        content = VALID.replace(
            b'id = "product-tests"',
            b'id = "infrastructure-nix"',
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_duplicate_script(self):
        content = VALID.replace(
            b"product/verify-tests.sh",
            b"infrastructure/verify-nix.sh",
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_invalid_gate_identity(self):
        for value in (
            b"",
            b"Product",
            b"product tests",
            b"product/tests",
            b"../product",
        ):
            with self.subTest(value=value):
                content = VALID.replace(
                    b'"infrastructure-nix"',
                    b'"' + value + b'"',
                )

                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_invalid_package_identity(self):
        for value in (
            b"",
            b"Product",
            b"../product",
            b"product/tests",
        ):
            with self.subTest(value=value):
                content = VALID.replace(
                    b'package = "product"',
                    b'package = "' + value + b'"',
                )

                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_unsafe_script_paths(self):
        original = (
            b"tools/quality_gates/"
            b"infrastructure/verify-nix.sh"
        )

        for value in (
            b"",
            b"/tmp/verify.sh",
            b"../verify.sh",
            b"./verify.sh",
            b"tools/../verify.sh",
            b"tools//verify.sh",
            b".git/verify.sh",
            b"tools/verify.sh/",
            b"tools/verify.py",
        ):
            with self.subTest(value=value):
                content = VALID.replace(original, value)

                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_invalid_cache_policy(self):
        for value in (
            b"",
            b"true",
            b"always",
            b"shared",
            b"LOCAL",
        ):
            with self.subTest(value=value):
                content = VALID.replace(
                    b'cache = "local"',
                    b'cache = "' + value + b'"',
                )

                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_missing_and_unknown_fields(self):
        candidates = (
            VALID.replace(b"schema_version = 1", b""),
            VALID.replace(b'cache = "local"\n', b""),
            VALID.replace(b'package = "product"\n', b""),
            b"unknown = true\n" + VALID,
            VALID + b"\nunknown = true\n",
        )

        for content in candidates:
            with self.subTest(content=content):
                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_invalid_toml(self):
        for content in (
            b"",
            b"schema_version =",
            b"\xff",
            b"schema_version = 1\nschema_version = 1\n",
        ):
            with self.subTest(content=content):
                with self.assertRaises(GateManifestError):
                    decode_manifest(content)


if __name__ == "__main__":
    unittest.main()
