"""Independent deletion identity and phase lifecycle contracts."""

import hashlib
import json
import runpy
import unittest
from pathlib import Path

from tools.qualification.phases import (
    PhaseError,
    _receipt,
    qualify_phase,
    start_qualification,
)


FIXTURES = runpy.run_path(
    str(Path(__file__).with_name("test_phases.py"))
)


class DeletionPhaseTests(unittest.TestCase):

    def setUp(self):
        self.fixture = FIXTURES["QualificationPhaseTests"](
            "test_valid_complete_sequence"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.manifest = self.fixture.manifest

        self.entry = self.manifest["files"][0]
        self.entry["operation"] = "delete"

        self.name = self.entry["path"]
        self.path = self.root / self.name
        self.original = self.path.read_bytes()

        self.digest = hashlib.sha256(
            self.original
        ).hexdigest()

        self.identity = f"deleted:{self.digest}"

        self.fixture.manifest_path.write_text(
            json.dumps(self.manifest),
            encoding="utf-8",
        )

        self.evidence = start_qualification(
            self.root,
            self.fixture.manifest_path,
        )

        self.directory = self.root / self.evidence

        self.fixture.evidence = self.evidence
        self.fixture.directory = self.directory

        self.fixture.manifest_path = (
            self.directory / "manifest.json"
        )

        self.fixture.manifest_digest = (
            self.directory / "manifest.sha256"
        ).read_text().strip()

    def prepare_red(self):
        self.fixture.prepare_red()
        self.path.unlink()

    def read_receipt(self, phase):
        return json.loads(
            (self.directory / f"{phase}.json").read_text()
        )

    def synthetic_red(self, identity):
        self.prepare_red()

        identities = {
            self.name: identity,
        }

        for entry in self.manifest["files"]:
            if entry["role"] == "regression":
                name = entry["path"]

                identities[name] = hashlib.sha256(
                    (self.root / name).read_bytes()
                ).hexdigest()

        value = {
            "schemaVersion": 1,
            "phase": "red",
            "baseline": self.manifest["baseline"],
            "manifestSHA256": self.fixture.manifest_digest,
            "identities": identities,
        }

        (self.directory / "red.json").write_text(
            json.dumps(value),
            encoding="utf-8",
        )

        return value

    def verify_receipt(self):
        return _receipt(
            self.directory,
            self.manifest,
            self.fixture.manifest_digest,
            "red",
        )

    def test_valid_deletion_receipt(self):
        expected = self.synthetic_red(self.identity)

        try:
            self.assertEqual(
                self.verify_receipt(),
                expected,
            )
        except PhaseError as error:
            self.fail(f"Valid deletion receipt rejected: {error}")

    def test_plain_digest_for_deletion_rejected(self):
        self.synthetic_red(self.digest)

        with self.assertRaises(PhaseError):
            self.verify_receipt()

    def test_deletion_identity_for_modification_rejected(self):
        self.synthetic_red(self.identity)

        self.entry["operation"] = "modify"

        with self.assertRaises(PhaseError):
            self.verify_receipt()

    def test_valid_deletion_red(self):
        self.prepare_red()
        self.fixture.execute("red")

        receipt = self.read_receipt("red")

        self.assertEqual(
            receipt["identities"][self.name],
            self.identity,
        )

        self.assertFalse(self.path.exists())

    def test_valid_deletion_complete_sequence(self):
        self.prepare_red()
        self.fixture.execute("red")

        original_red = (
            self.directory / "red.json"
        ).read_bytes()

        self.fixture.execute("green")

        self.fixture.prepare_boundary()
        self.fixture.execute("boundary")

        for phase in ("red", "green", "boundary"):
            with self.subTest(phase=phase):
                receipt = self.read_receipt(phase)

                self.assertEqual(
                    receipt["identities"][self.name],
                    self.identity,
                )

        self.assertEqual(
            (self.directory / "red.json").read_bytes(),
            original_red,
        )

        self.assertFalse(self.path.exists())
        self.assertEqual(len(self.fixture.calls), 3)

    def test_recreated_file_during_execution_rejected(self):
        self.prepare_red()

        def run(command, **kwargs):
            result = self.fixture.run_command(
                command,
                **kwargs,
            )

            self.path.write_bytes(self.original)

            return result

        with self.assertRaises(PhaseError):
            qualify_phase(
                self.root,
                self.evidence,
                "red",
                run=run,
            )

        self.assertEqual(len(self.fixture.calls), 1)

        self.assertFalse(
            (self.directory / "red.json").exists()
        )

    def test_missing_deletion_before_execution_rejected(self):
        self.fixture.prepare_red()

        self.fixture.reject("red")

        self.assertFalse(
            (self.directory / "red.json").exists()
        )


if __name__ == "__main__":
    unittest.main()
