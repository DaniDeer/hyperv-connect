"""Independent native race cache receipt authorization."""

import base64
import hashlib
import json
import tempfile
import unittest
import zlib

from pathlib import Path
from types import SimpleNamespace

from tools.development_support.evidence import EvidenceError
from tools.development_support.race_receipt import (
    decode_race_receipt,
    encode_race_receipt,
)
from tools.qualification.commit import (
    CommitError,
    _verify_canonical_evidence,
)


PACKAGE = "example.org/project/internal/example"
KEY = "a" * 64


def event(action, test=None):
    value = {"Action": action, "Package": PACKAGE}

    if test is not None:
        value["Test"] = test

    return json.dumps(value) + "\n"


LOG = (
    event("start")
    + (event("run", "TestExample") + event("pass", "TestExample")) * 3
    + event("pass")
)


def receipt(log=LOG, package=PACKAGE):
    raw = log.encode("utf-8")
    digest = hashlib.sha256(raw).hexdigest()
    encoded = base64.b64encode(zlib.compress(raw)).decode("ascii")

    return (
        f"RACE-PACKAGE-CACHE-EVIDENCE: "
        f"{package} {KEY} {digest} {encoded}"
    )


RECEIPT = receipt()
HIT = f"RACE CACHE HIT: {PACKAGE}\n"
FRAME = RECEIPT + "\n" + HIT

PREFIX = (
    "PASS: verify-infrastructure.sh (1s)\n"
    "=== Race-enabled regression ===\n"
)

COVERAGE = (
    "=== Coverage collection ===\n"
    "=== Coverage summary ===\n"
    "=== HTML coverage report ===\n"
    "All Go test checks passed.\n"
)

SUFFIX = (
    "PASS: verify-tests.sh (1s)\n"
    "PASS: verify-security.sh (1s)\n"
    "All 3 quality gates passed in 3s.\n"
)


class RaceReceiptTests(unittest.TestCase):

    def test_independent_encoding(self):
        self.assertEqual(
            encode_race_receipt(PACKAGE, KEY, LOG),
            RECEIPT,
        )
        self.assertEqual(
            decode_race_receipt(RECEIPT),
            (PACKAGE, KEY, LOG),
        )

    def test_wrong_package(self):
        with self.assertRaises(EvidenceError):
            decode_race_receipt(
                receipt(package=PACKAGE + "/other")
            )

    def test_incomplete_execution(self):
        with self.assertRaises(EvidenceError):
            decode_race_receipt(receipt(event("start")))

    def test_changed_digest(self):
        with self.assertRaises(EvidenceError):
            decode_race_receipt(
                RECEIPT.replace(
                    hashlib.sha256(LOG.encode()).hexdigest(),
                    "f" * 64,
                )
            )

    def test_invalid_encoding(self):
        with self.assertRaises(EvidenceError):
            decode_race_receipt(
                RECEIPT.rsplit(" ", 1)[0] + " invalid!"
            )

    def test_trailing_compressed_data(self):
        prefix, payload = RECEIPT.rsplit(" ", 1)

        modified = base64.b64encode(
            base64.b64decode(payload) + b"trailing"
        ).decode()

        with self.assertRaises(EvidenceError):
            decode_race_receipt(prefix + " " + modified)

    def test_excessive_decompressed_size(self):
        with self.assertRaises(EvidenceError):
            decode_race_receipt(
                receipt("x" * (8 * 1024 * 1024 + 1))
            )


class RaceAuthorizationTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)

        self.profile = SimpleNamespace(
            gates=("infrastructure", "tests", "security"),
            cached_command=("just", "verify-all-cached"),
            cached_gates=("tests",),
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

    def test_valid_local_receipt(self):
        self.verify(PREFIX + FRAME + COVERAGE + SUFFIX)

    def test_fresh_execution_rejects_receipt(self):
        self.reject(
            PREFIX + FRAME + COVERAGE + SUFFIX,
            allow_cached=False,
        )

    def test_unauthorized_cache_policy(self):
        self.profile.cached_gates = ()
        self.reject(PREFIX + FRAME + COVERAGE + SUFFIX)

    def test_duplicate_package_receipt(self):
        self.reject(PREFIX + FRAME + FRAME + COVERAGE + SUFFIX)

    def test_outside_race_stage(self):
        self.reject(PREFIX + COVERAGE + FRAME + SUFFIX)

    def test_before_tests_gate(self):
        self.reject(FRAME + PREFIX + COVERAGE + SUFFIX)

    def test_orphan_cache_hit(self):
        self.reject(PREFIX + HIT + COVERAGE + SUFFIX)

    def test_missing_hit_confirmation(self):
        self.reject(PREFIX + RECEIPT + "\n" + COVERAGE + SUFFIX)

    def test_changed_receipt_rejected(self):
        self.reject(
            PREFIX + receipt(event("start")) + "\n"
            + HIT + COVERAGE + SUFFIX
        )

    def test_nested_whole_test_cache(self):
        log = (
            "=== Race-enabled regression ===\n"
            + FRAME + COVERAGE
        )

        digest = hashlib.sha256(log.encode()).hexdigest()

        canonical = (
            "PASS: verify-infrastructure.sh (1s)\n"
            "=== Cached Go test evidence ===\n"
            + log + "\n"
            + f"CACHED: verify-tests.sh (input={KEY} log={digest})\n"
            + "PASS: verify-security.sh (1s)\n"
            + "All 3 quality gates passed in 3s.\n"
        )

        self.verify(canonical)
