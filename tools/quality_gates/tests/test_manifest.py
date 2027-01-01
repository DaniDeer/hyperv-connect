"""Independent quality gate manifest acquisition regressions."""

import hashlib
import os
import tempfile
import tomllib
import unittest
from pathlib import Path

from test_contract import VALID

from tools.quality_gates.contract import (
    GateManifestError,
    MAX_MANIFEST_BYTES,
    decode_manifest,
)
from tools.quality_gates.manifest import load_manifest


ROOT = Path(__file__).resolve().parents[3]
MANIFEST_NAME = "quality-gates.toml"


class ManifestAcquisitionTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / MANIFEST_NAME

    def load(self, root=None):
        try:
            return load_manifest(
                self.root if root is None else root,
            )
        except GateManifestError as error:
            self.fail(f"Valid manifest rejected: {error}")

    def test_valid_manifest(self):
        self.path.write_bytes(VALID)

        self.assertEqual(
            self.load(),
            decode_manifest(VALID),
        )

    def test_exact_byte_identity(self):
        content = VALID + b"\n# Manifest comment\n"
        self.path.write_bytes(content)

        self.assertEqual(
            self.load().identity,
            hashlib.sha256(content).hexdigest(),
        )

    def test_exact_size_limit(self):
        content = (
            VALID
            + b"#"
            + b"x" * (
                MAX_MANIFEST_BYTES - len(VALID) - 1
            )
        )

        self.path.write_bytes(content)

        self.assertEqual(
            self.load(),
            decode_manifest(content),
        )

    def test_independent_repository_roots(self):
        self.path.write_bytes(VALID)

        other = self.root / "other"
        other.mkdir()

        content = VALID + b"\n# Independent root\n"

        (other / MANIFEST_NAME).write_bytes(content)

        self.assertEqual(
            self.load(),
            decode_manifest(VALID),
        )
        self.assertEqual(
            self.load(other),
            decode_manifest(content),
        )

    def test_missing_manifest(self):
        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_invalid_manifest(self):
        self.path.write_bytes(b"invalid TOML")

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_empty_manifest(self):
        self.path.write_bytes(b"")

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_oversized_manifest(self):
        self.path.write_bytes(
            VALID + b"#" + b"x" * MAX_MANIFEST_BYTES,
        )

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_manifest_directory_rejected(self):
        self.path.mkdir()

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_manifest_symlink_rejected(self):
        target = self.root / "target.toml"
        target.write_bytes(VALID)

        self.path.symlink_to(target)

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_dangling_symlink_rejected(self):
        self.path.symlink_to(
            self.root / "missing.toml",
        )

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_manifest_hardlink_rejected(self):
        target = self.root / "target.toml"
        target.write_bytes(VALID)

        os.link(target, self.path)

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    @unittest.skipUnless(
        hasattr(os, "mkfifo"),
        "FIFO acquisition requires POSIX",
    )
    def test_manifest_fifo_rejected(self):
        os.mkfifo(self.path)

        with self.assertRaises(GateManifestError):
            load_manifest(self.root)

    def test_repository_manifest(self):
        manifest = self.load(ROOT)

        with (ROOT / "qualification.toml").open("rb") as stream:
            previous = tomllib.load(stream)

        expected = (
            ("infrastructure", "infrastructure", "never"),
            ("formatting", "product", "never"),
            ("code", "product", "never"),
            ("tests", "product", "local"),
            ("security", "security", "never"),
            ("documentation", "documentation", "never"),
        )

        self.assertEqual(
            tuple(gate.id for gate in manifest.gates),
            (
                "infrastructure",
                "formatting",
                "code",
                "tests",
                "security",
                "documentation",
            ),
        )

        self.assertEqual(
            tuple(
                (gate.id, gate.package, gate.cache)
                for gate in manifest.gates
            ),
            expected,
        )

        for gate in manifest.gates:
            with self.subTest(gate=gate.id):
                self.assertEqual(
                    gate.script,
                    f"scripts/verify-{gate.id}.sh",
                )
                self.assertTrue(
                    (ROOT / gate.script).is_file(),
                )


if __name__ == "__main__":
    unittest.main()
