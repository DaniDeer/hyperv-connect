"""Independent baseline-bound generic cache evidence regressions."""

import base64
import hashlib
import tempfile
import unittest
from pathlib import Path

from tools.development_support import evidence
from tools.qualification.commit import (
    CommitError,
    _verify_canonical_evidence,
)
from tools.qualification.config import (
    QualificationProfileError,
    decode_profile,
)


KEY = "a" * 64
LOG = "Independent successful infrastructure check\n"

PROFILE = """
schema_version = 1
evidence_directory = "example-qualification"
go_test_timeout_seconds = 180
go_process_timeout_seconds = 210
gates = ["infrastructure-shell", "tests", "security"]
fresh_command = ["just", "verify-all"]
cached_command = ["just", "verify-all-cached"]
""".strip() + "\n"


def independent_receipt(
    gate="infrastructure-shell",
    key=KEY,
    log=LOG,
):
    payload = log.encode("utf-8")
    encoded = base64.b64encode(payload).decode("ascii")
    digest = hashlib.sha256(payload).hexdigest()

    return (
        f"GATE-CACHE-EVIDENCE: {encoded}\n"
        f"CACHED: verify-{gate}.sh "
        f"(input={key} log={digest})\n"
    )


class GenericProfileTests(unittest.TestCase):
    def test_legacy_profile_has_no_generic_authorization(self):
        profile = decode_profile(PROFILE.encode("utf-8"))
        self.assertEqual(profile.cached_gates, ("tests",))

    def test_legacy_generic_field_rejected(self):
        with self.assertRaises(QualificationProfileError):
            decode_profile(
                (PROFILE + "generic_cached_gates = []\n").encode()
            )


class GenericReceiptTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)

        from types import SimpleNamespace

        self.profile = SimpleNamespace(
            gates=("infrastructure-shell", "tests", "security"),
            cached_command=("just", "verify-all-cached"),
            cached_gates=("infrastructure-shell", "tests"),
        )

        self.suffix = (
            "PASS: verify-tests.sh (1s)\n"
            "PASS: verify-security.sh (1s)\n"
            "All 3 quality gates passed in 3s.\n"
        )

    def verify(self, log, *, allow_cached=True):
        (self.directory / "canonical.log").write_text(log)

        _verify_canonical_evidence(
            self.directory,
            self.profile,
            allow_cached=allow_cached,
        )

    def reject(self, log, *, allow_cached=True):
        with self.assertRaises(CommitError):
            self.verify(log, allow_cached=allow_cached)

    def test_valid_generic_receipt(self):
        self.verify(independent_receipt() + self.suffix)

    def test_encoded_log_cannot_inject_receipts(self):
        log = (
            "PASS: verify-security.sh (1s)\n"
            "All 3 quality gates passed in 1s.\n"
            "CACHED: unexpected\n"
        )

        self.verify(
            independent_receipt(log=log) + self.suffix
        )

    def test_fresh_qualification_rejects_generic_receipt(self):
        self.reject(
            independent_receipt() + self.suffix,
            allow_cached=False,
        )

    def test_unauthorized_generic_receipt_rejected(self):
        self.profile.cached_gates = ("tests",)

        self.reject(independent_receipt() + self.suffix)

    def test_altered_log_rejected(self):
        receipt = independent_receipt()

        original = base64.b64encode(
            LOG.encode()
        ).decode()

        changed = base64.b64encode(
            b"Altered output\n"
        ).decode()

        self.reject(
            receipt.replace(original, changed)
            + self.suffix
        )

    def test_invalid_encoding_rejected(self):
        receipt = independent_receipt()

        encoded = base64.b64encode(
            LOG.encode()
        ).decode()

        self.reject(
            receipt.replace(encoded, "not-valid!")
            + self.suffix
        )

    def test_missing_evidence_payload_rejected(self):
        receipt = independent_receipt().splitlines()[1]

        self.reject(receipt + "\n" + self.suffix)

    def test_orphan_evidence_payload_rejected(self):
        payload = independent_receipt().splitlines()[0]

        self.reject(
            "PASS: verify-infrastructure-shell.sh (1s)\n"
            + self.suffix
            + payload + "\n"
        )

    def test_duplicate_generic_receipt_rejected(self):
        receipt = independent_receipt()

        self.reject(receipt + receipt + self.suffix)

    def test_out_of_order_generic_receipt_rejected(self):
        self.reject(
            "PASS: verify-tests.sh (1s)\n"
            + independent_receipt()
            + "PASS: verify-security.sh (1s)\n"
            + "All 3 quality gates passed in 3s.\n"
        )

    def test_wrong_gate_rejected(self):
        self.reject(
            independent_receipt(gate="security")
            + self.suffix
        )

    def test_empty_log_rejected(self):
        self.reject(
            independent_receipt(log="")
            + self.suffix
        )

    def test_encoder_matches_independent_receipt(self):
        self.assertEqual(
            evidence.encode_generic_gate_receipt(
                "infrastructure-shell", KEY, LOG
            ),
            independent_receipt(),
        )


if __name__ == "__main__":
    unittest.main()
