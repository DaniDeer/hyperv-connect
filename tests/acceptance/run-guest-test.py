#!/usr/bin/env python3
"""Regression tests for guest acceptance orchestration."""

from pathlib import Path
import subprocess
import tempfile
import unittest


ORCHESTRATOR = Path(__file__).resolve().with_name("run-guest.sh")

CHECKS = (
    "Guest interface exists",
    "Expected guest IPv4 address",
    "Default route through gateway",
    "Local HTTP service",
    "Local DNS over UDP",
    "Local DNS over TCP",
    "Default system resolver",
    "Host DNS over UDP",
    "Host DNS over TCP",
    "Host DNS through system resolver",
    "External TCP: no authorized endpoint configured # SKIP",
    "Negative TCP policy: no test endpoint configured # SKIP",
)


def valid_report():
    return "\n".join([
        "TAP version 13",
        *(
            f"ok {index} - {description}"
            for index, description in enumerate(CHECKS, 1)
        ),
        "1..12",
        "",
    ])


class GuestEvidenceTests(unittest.TestCase):
    def validate(self, content):
        with tempfile.TemporaryDirectory() as directory:
            report = Path(directory) / "guest.tap"
            report.write_text(content)

            return subprocess.run(
                [
                    "bash",
                    "-c",
                    'source "$1"; validate_guest_report "$2"',
                    "guest-evidence-test",
                    str(ORCHESTRATOR),
                    str(report),
                ],
                capture_output=True,
                text=True,
                timeout=5,
            )

    def assert_invalid(self, content):
        result = self.validate(content)

        self.assertNotEqual(result.returncode, 0)
        self.assertIn(
            "Invalid or incomplete guest acceptance evidence",
            result.stderr,
        )

    def test_valid_report(self):
        result = self.validate(valid_report())

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Guest TAP evidence validated", result.stdout)

    def test_failed_check(self):
        self.assert_invalid(
            valid_report().replace("ok 4 -", "not ok 4 -")
        )

    def test_required_check_skipped(self):
        self.assert_invalid(
            valid_report().replace(
                "Local HTTP service",
                "Local HTTP service # SKIP",
            )
        )

    def test_missing_check(self):
        self.assert_invalid(
            valid_report().replace(
                "ok 4 - Local HTTP service\n",
                "",
            )
        )

    def test_missing_plan(self):
        self.assert_invalid(
            valid_report().replace("1..12\n", "")
        )

    def test_incorrect_plan(self):
        self.assert_invalid(
            valid_report().replace("1..12", "1..11")
        )

    def test_duplicate_plan(self):
        self.assert_invalid(valid_report() + "1..12\n")

    def test_duplicate_number(self):
        self.assert_invalid(
            valid_report().replace("ok 4 -", "ok 3 -")
        )

    def test_unexpected_skip(self):
        self.assert_invalid(
            valid_report().replace(
                CHECKS[10],
                "Unexpected check # SKIP",
            )
        )

    def test_missing_expected_skip(self):
        self.assert_invalid(
            valid_report().replace(
                CHECKS[10],
                "External TCP connection",
            )
        )

    def test_invalid_header(self):
        self.assert_invalid(
            valid_report().replace(
                "TAP version 13",
                "TAP version 12",
            )
        )

    def test_trailing_content(self):
        self.assert_invalid(valid_report() + "unexpected\n")

    def test_replaced_required_check(self):
        self.assert_invalid(
            valid_report().replace(
                "Local HTTP service",
                "Unrelated successful check",
            )
        )

    def test_duplicate_required_check(self):
        self.assert_invalid(
            valid_report().replace(
                "Local HTTP service",
                "Guest interface exists",
            )
        )

    def test_reordered_required_checks(self):
        self.assert_invalid(
            valid_report().replace(
                "ok 5 - Local DNS over UDP\n"
                "ok 6 - Local DNS over TCP",
                "ok 5 - Local DNS over TCP\n"
                "ok 6 - Local DNS over UDP",
            )
        )

    def test_empty_report(self):
        self.assert_invalid("")


class GuestSequenceTests(unittest.TestCase):
    EXPECTED = [
        "service:start",
        "gateway:ready",
        "guest:guest.tap",
        "network:initial",
        "confirm:initial",
        "recovery",
        "guest:guest-recovered.tap",
        "network:recovered",
        "confirm:recovered",
        "network:shutdown",
        "confirm:shutdown",
        "service:stop",
    ]

    def run_sequence(self, failure=""):
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [
                    "bash",
                    "-c",
                    r"""
source "$1"

report_dir="$2"
failure="$3"

event() {
    printf 'EVENT:%s\n' "$1"

    if [[ "$failure" == "$1" ]]; then
        return 1
    fi
}

service_control() {
    event "service:$1"
}

wait_for_gateway() {
    event "gateway:ready"
}

run_guest_checks() {
    event "guest:${1##*/}"
}

network_probes() {
    event "network:$1"
}

confirm() {
    case "$1" in
        "Confirm initial"*)
            event "confirm:initial"
            ;;
        "Confirm recovered"*)
            event "confirm:recovered"
            ;;
        "Confirm active"*)
            event "confirm:shutdown"
            ;;
        *)
            return 99
            ;;
    esac
}

bash() {
    [[ "$1" == "$ROOT/recovery.sh" ]] || return 99
    [[ "$RECOVERY_MANAGED" == "1" ]] || return 99
    [[ "$RECOVERY_TIMEOUT" == "120" ]] || return 99
    [[ "$ACCEPTANCE_REPORT" == "$report_dir/recovery.tap" ]] ||
        return 99

    event recovery
}

trap cleanup EXIT
run_acceptance
""",
                    "guest-sequence-test",
                    str(ORCHESTRATOR),
                    directory,
                    failure,
                ],
                capture_output=True,
                text=True,
                timeout=5,
            )

        events = [
            line.removeprefix("EVENT:")
            for line in result.stdout.splitlines()
            if line.startswith("EVENT:")
        ]

        return result, events

    def test_complete_sequence(self):
        result, events = self.run_sequence()

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(events, self.EXPECTED)
        self.assertIn(
            "PASS: Guest acceptance sequence completed.",
            result.stdout,
        )

    def assert_failed_sequence(self, failure):
        result, events = self.run_sequence(failure)

        self.assertNotEqual(result.returncode, 0)

        index = self.EXPECTED.index(failure)

        self.assertEqual(
            events,
            self.EXPECTED[:index + 1] + ["service:stop"],
        )

        self.assertNotIn(
            "PASS: Guest acceptance sequence completed.",
            result.stdout,
        )

    def test_start_failure_cleanup(self):
        self.assert_failed_sequence("service:start")

    def test_readiness_failure_cleanup(self):
        self.assert_failed_sequence("gateway:ready")

    def test_guest_check_failure_cleanup(self):
        self.assert_failed_sequence("guest:guest.tap")

    def test_initial_probe_failure_cleanup(self):
        self.assert_failed_sequence("network:initial")

    def test_initial_confirmation_failure_cleanup(self):
        self.assert_failed_sequence("confirm:initial")

    def test_recovery_failure_cleanup(self):
        self.assert_failed_sequence("recovery")

    def test_recovered_guest_failure_cleanup(self):
        self.assert_failed_sequence("guest:guest-recovered.tap")

    def test_recovered_probe_failure_cleanup(self):
        self.assert_failed_sequence("network:recovered")

    def test_recovered_confirmation_failure_cleanup(self):
        self.assert_failed_sequence("confirm:recovered")

    def test_shutdown_probe_failure_cleanup(self):
        self.assert_failed_sequence("network:shutdown")

    def test_shutdown_confirmation_failure_cleanup(self):
        self.assert_failed_sequence("confirm:shutdown")

    def test_service_stop_failure(self):
        result, events = self.run_sequence("service:stop")

        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(
            events,
            self.EXPECTED + ["service:stop"],
        )
        self.assertIn(
            "Guest service cleanup failed",
            result.stderr,
        )
        self.assertNotIn(
            "PASS: Guest acceptance sequence completed.",
            result.stdout,
        )


if __name__ == "__main__":
    unittest.main(verbosity=2)
