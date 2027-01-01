"""Supplementary declarative quality gate boundaries."""

import hashlib
import unittest

from test_contract import VALID

from tools.quality_gates.contract import (
    GateManifestError,
    MAX_GATES,
    MAX_ID_LENGTH,
    MAX_MANIFEST_BYTES,
    MAX_SCRIPT_LENGTH,
    decode_manifest,
)


def make_manifest(count):
    lines = ["schema_version = 1"]

    for index in range(count):
        suffix = (
            chr(ord("a") + index // 26)
            + chr(ord("a") + index % 26)
        )

        lines.extend((
            "",
            "[[gates]]",
            f'id = "gate-{suffix}"',
            'package = "example"',
            f'script = "scripts/verify-{suffix}.sh"',
            'cache = "never"',
        ))

    return "\n".join(lines).encode()


class GateManifestBoundaryTests(unittest.TestCase):

    def test_exact_manifest_size(self):
        content = (
            VALID
            + b"#"
            + b"x" * (
                MAX_MANIFEST_BYTES - len(VALID) - 1
            )
        )

        self.assertEqual(len(content), MAX_MANIFEST_BYTES)

        result = decode_manifest(content)

        self.assertEqual(
            result.identity,
            hashlib.sha256(content).hexdigest(),
        )

    def test_oversized_manifest(self):
        content = (
            VALID
            + b"#"
            + b"x" * MAX_MANIFEST_BYTES
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_invalid_source_types(self):
        for value in (
            None,
            "",
            VALID.decode(),
            bytearray(VALID),
            memoryview(VALID),
            42,
            [],
            {},
        ):
            with self.subTest(value=type(value).__name__):
                with self.assertRaises(GateManifestError):
                    decode_manifest(value)

    def test_maximum_gate_count(self):
        result = decode_manifest(
            make_manifest(MAX_GATES),
        )

        self.assertEqual(len(result.gates), MAX_GATES)
        self.assertEqual(result.gates[0].id, "gate-aa")
        self.assertEqual(result.gates[-1].id, "gate-cl")

    def test_excessive_gate_count(self):
        with self.assertRaises(GateManifestError):
            decode_manifest(
                make_manifest(MAX_GATES + 1),
            )

    def test_maximum_identity_length(self):
        identity = b"a" * MAX_ID_LENGTH

        result = decode_manifest(
            VALID.replace(
                b"infrastructure-nix",
                identity,
            ),
        )

        self.assertEqual(
            result.gates[0].id,
            identity.decode(),
        )

    def test_oversized_identity(self):
        content = VALID.replace(
            b"infrastructure-nix",
            b"a" * (MAX_ID_LENGTH + 1),
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_maximum_script_path(self):
        path = (
            "a" * 250
            + "/"
            + "b" * 250
            + "/"
            + "c" * 7
            + ".sh"
        )

        self.assertEqual(len(path), MAX_SCRIPT_LENGTH)

        result = decode_manifest(
            VALID.replace(
                b"product/verify-tests.sh",
                b"product/verify-tests.sh",
            ).replace(
                b"tools/quality_gates/product/verify-tests.sh",
                path.encode(),
            ),
        )

        self.assertEqual(result.gates[1].script, path)

    def test_oversized_script_path(self):
        path = (
            b"a/" * MAX_SCRIPT_LENGTH
            + b"verify.sh"
        )

        content = VALID.replace(
            b"tools/quality_gates/product/verify-tests.sh",
            path,
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_oversized_script_component(self):
        content = VALID.replace(
            b"tools/quality_gates/product/verify-tests.sh",
            b"scripts/" + b"a" * 256 + b".sh",
        )

        with self.assertRaises(GateManifestError):
            decode_manifest(content)

    def test_invalid_gate_collection_types(self):
        for declaration in (
            b'gates = "example"',
            b"gates = true",
            b"gates = 1",
            b"gates = {}",
            b"gates = [1]",
            b'gates = ["example"]',
        ):
            with self.subTest(declaration=declaration):
                with self.assertRaises(GateManifestError):
                    decode_manifest(
                        b"schema_version = 1\n"
                        + declaration
                        + b"\n",
                    )

    def test_invalid_gate_field_types(self):
        candidates = (
            VALID.replace(
                b'id = "product-tests"',
                b"id = 1",
            ),
            VALID.replace(
                b'package = "product"',
                b"package = true",
            ),
            VALID.replace(
                b'script = "tools/quality_gates/product/verify-tests.sh"',
                b"script = []",
            ),
            VALID.replace(
                b'cache = "never"',
                b"cache = []",
            ),
            VALID.replace(
                b'cache = "never"',
                b"cache = {}",
            ),
        )

        for content in candidates:
            with self.subTest(content=content):
                with self.assertRaises(GateManifestError):
                    decode_manifest(content)

    def test_independent_manifest_decoding(self):
        first = decode_manifest(VALID)
        second = decode_manifest(VALID)

        self.assertEqual(first, second)
        self.assertIsNot(first, second)
        self.assertIsNot(first.gates, second.gates)
        self.assertIsNot(
            first.gates[0],
            second.gates[0],
        )

    def test_package_may_own_multiple_gates(self):
        content = make_manifest(3)

        result = decode_manifest(content)

        self.assertEqual(
            tuple(gate.package for gate in result.gates),
            ("example", "example", "example"),
        )
        self.assertEqual(
            len({gate.id for gate in result.gates}),
            3,
        )


if __name__ == "__main__":
    unittest.main()
