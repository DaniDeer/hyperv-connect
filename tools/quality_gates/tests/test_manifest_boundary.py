"""Supplementary quality gate manifest acquisition boundaries."""

import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from test_contract import VALID

from tools.quality_gates.contract import (
    GateManifestError,
    decode_manifest,
)
from tools.quality_gates.manifest import load_manifest


class ManifestAcquisitionBoundaryTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "quality-gates.toml"

        self.path.write_bytes(VALID)

    def test_explicit_string_root(self):
        self.assertEqual(
            load_manifest(str(self.root)),
            decode_manifest(VALID),
        )

    def test_read_only_manifest(self):
        self.path.chmod(0o444)

        self.assertEqual(
            load_manifest(self.root),
            decode_manifest(VALID),
        )

    def test_invalid_root_values(self):
        for root in (None, "", 42, [], {}, b"example"):
            with self.subTest(root=root):
                with self.assertRaises(GateManifestError):
                    load_manifest(root)

    def test_nonexistent_repository_root(self):
        with self.assertRaises(GateManifestError):
            load_manifest(self.root / "missing")

    def test_regular_file_as_repository_root(self):
        with self.assertRaises(GateManifestError):
            load_manifest(self.path)

    def test_nul_repository_root(self):
        with self.assertRaises(GateManifestError):
            load_manifest("invalid\x00root")

    def test_acquisition_failure(self):
        with patch(
            "tools.quality_gates.manifest.os.open",
            side_effect=PermissionError("Denied"),
        ):
            with self.assertRaises(GateManifestError):
                load_manifest(self.root)

    def test_read_failure_closes_descriptor(self):
        original_close = os.close

        with (
            patch(
                "tools.quality_gates.manifest.os.read",
                side_effect=OSError("Read failed"),
            ),
            patch(
                "tools.quality_gates.manifest.os.close",
                wraps=original_close,
            ) as close,
        ):
            with self.assertRaises(GateManifestError):
                load_manifest(self.root)

            close.assert_called_once()

    def test_manifest_modified_during_acquisition(self):
        original_read = os.read
        modified = False

        def read_and_modify(descriptor, size):
            nonlocal modified

            content = original_read(descriptor, size)

            if not modified:
                modified = True

                with self.path.open("ab") as stream:
                    stream.write(b"\n# Changed\n")

            return content

        with patch(
            "tools.quality_gates.manifest.os.read",
            side_effect=read_and_modify,
        ):
            with self.assertRaises(GateManifestError):
                load_manifest(self.root)

        self.assertTrue(modified)

    def test_manifest_replaced_during_acquisition(self):
        original_read = os.read
        replaced = False

        def read_and_replace(descriptor, size):
            nonlocal replaced

            content = original_read(descriptor, size)

            if not replaced:
                replaced = True

                replacement = self.root / "replacement.toml"
                replacement.write_bytes(VALID)

                replacement.replace(self.path)

            return content

        with patch(
            "tools.quality_gates.manifest.os.read",
            side_effect=read_and_replace,
        ):
            with self.assertRaises(GateManifestError):
                load_manifest(self.root)

        self.assertTrue(replaced)


if __name__ == "__main__":
    unittest.main()
