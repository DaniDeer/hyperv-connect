#!/usr/bin/env python3
"""Regression tests for guest acceptance orchestration."""

from pathlib import Path
import os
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


class GuestRecoveryEvidenceTests(unittest.TestCase):
    REPORT = (
        "TAP version 13\n"
        "1..3\n"
        "ok 1 - Initial gateway connectivity\n"
        "ok 2 - Transport interruption\n"
        "ok 3 - Gateway recovery\n"
        "# Recovery observation: 2 seconds\n"
    )

    def validate(self, content):
        with tempfile.TemporaryDirectory() as directory:
            report = Path(directory) / "recovery.tap"

            if content is not None:
                report.write_text(content)

            return subprocess.run(
                [
                    "bash",
                    "-c",
                    'source "$1"; validate_recovery_report "$2"',
                    "recovery-evidence-test",
                    str(ORCHESTRATOR),
                    str(report),
                ],
                capture_output=True,
                text=True,
                timeout=5,
            )

    def test_valid_recovery_report(self):
        result = self.validate(self.REPORT)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_missing_recovery_report(self):
        self.assertNotEqual(self.validate(None).returncode, 0)

    def test_failed_recovery_report(self):
        report = self.REPORT.replace("ok 3 -", "not ok 3 -")
        self.assertNotEqual(self.validate(report).returncode, 0)

    def test_skipped_recovery_check(self):
        report = self.REPORT.replace(
            "Gateway recovery\n",
            "Gateway recovery # SKIP\n",
        )
        self.assertNotEqual(self.validate(report).returncode, 0)

    def test_invalid_recovery_observation(self):
        report = self.REPORT.replace("2 seconds", "-1 seconds")
        self.assertNotEqual(self.validate(report).returncode, 0)

    def test_trailing_recovery_content(self):
        report = self.REPORT + "unexpected\n"
        self.assertNotEqual(self.validate(report).returncode, 0)


class NetworkProbeWrapperTests(unittest.TestCase):
    def invoke_wrapper(self, body):
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [
                    "bash",
                    "-c",
                    'source "$1"; report_dir="$2"; ' + body,
                    "network-probe-wrapper-test",
                    str(ORCHESTRATOR),
                    directory,
                ],
                capture_output=True,
                text=True,
                timeout=5,
            )
            log = Path(directory) / "network-hold.log"
            contents = log.read_text() if log.exists() else ""
            return result, contents

    def test_ready_file_arguments_reach_probe_and_output_is_live_and_logged(self):
        result, contents = self.invoke_wrapper(
            'invoke_network_probes() { printf "ARGS:%s\\n" "$*"; } '
            '; network_probes hold --ready-file /tmp/hold.ready'
        )

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("ARGS:hold --ready-file /tmp/hold.ready", result.stdout)
        self.assertEqual(contents, "ARGS:hold --ready-file /tmp/hold.ready\n")

    def test_probe_failure_propagates_through_tee(self):
        result, contents = self.invoke_wrapper(
            'invoke_network_probes() { printf "probe-output\\n"; return 37; } '
            '; network_probes hold --ready-file /tmp/hold.ready'
        )

        self.assertEqual(result.returncode, 37)
        self.assertIn("probe-output", result.stdout)
        self.assertEqual(contents, "probe-output\n")


class ShutdownAuthorizationTests(unittest.TestCase):
    def authorize(self, input_text):
        return subprocess.run(
            [
                "bash",
                "-c",
                'source "$1"; authorize_shutdown_probe',
                "shutdown-authorization-test",
                str(ORCHESTRATOR),
            ],
            input=input_text,
            capture_output=True,
            text=True,
            timeout=5,
        )

    def test_exact_yes_authorizes_shutdown_probe(self):
        result = self.authorize("YES\n")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_missing_or_invalid_authorization_fails_safely(self):
        for value in ("", "NO\n", "yes\n"):
            with self.subTest(value=value):
                result = self.authorize(value)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("network-shutdown", result.stdout)


class GuestProfileTests(unittest.TestCase):
    PROFILE = {
        "GUEST_INTERFACE": "hvconnect0",
        "GUEST_ADDRESS": "192.168.127.2/24",
        "GATEWAY_IP": "192.168.127.1",
        "GATEWAY_NAME": "gateway.hyperv-connect.test",
        "TEST_FQDN": "server.example.test",
        "EXPECTED_IPV4": "192.0.2.10",
    }

    def validate(self, **overrides):
        environment = os.environ.copy()
        environment.update(self.PROFILE)
        environment.update(overrides)

        return subprocess.run(
            [
                "bash",
                "-c",
                'source "$1"; validate_guest_profile',
                "guest-profile-test",
                str(ORCHESTRATOR),
            ],
            env=environment,
            capture_output=True,
            text=True,
            timeout=5,
        )

    def test_valid_profile(self):
        result = self.validate()
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_interface_with_leading_underscore(self):
        result = self.validate(GUEST_INTERFACE="_hvconnect0")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_reject_noncanonical_guest_address(self):
        for address in (
            "192.168.127.2",
            "192.168.127.2/255.255.255.0",
            "192.168.127.2/024",
        ):
            with self.subTest(address=address):
                result = self.validate(GUEST_ADDRESS=address)
                self.assertNotEqual(result.returncode, 0)

    def test_invalid_interface(self):
        result = self.validate(GUEST_INTERFACE="../invalid")
        self.assertNotEqual(result.returncode, 0)

    def test_invalid_guest_address(self):
        result = self.validate(GUEST_ADDRESS="invalid")
        self.assertNotEqual(result.returncode, 0)

    def test_gateway_outside_guest_network(self):
        result = self.validate(GATEWAY_IP="192.168.128.1")
        self.assertNotEqual(result.returncode, 0)

    def test_gateway_equals_guest_address(self):
        result = self.validate(GATEWAY_IP="192.168.127.2")
        self.assertNotEqual(result.returncode, 0)

    def test_invalid_dns_name(self):
        result = self.validate(TEST_FQDN="-invalid.example")
        self.assertNotEqual(result.returncode, 0)

    def test_invalid_expected_address(self):
        result = self.validate(EXPECTED_IPV4="0.0.0.0")
        self.assertNotEqual(result.returncode, 0)


class GuestServiceStateTests(unittest.TestCase):
    def validate(self, state, status=0):
        return subprocess.run(
            [
                "bash",
                "-c",
                """
source "$1"

timeout() {
    printf '%s\\n' "$2_STATE"
    return "$3_STATUS"
}

guest_service_stopped
""".replace(
                    '"$2_STATE"', '"$MOCK_STATE"',
                ).replace(
                    '"$3_STATUS"', '"$MOCK_STATUS"',
                ),
                "guest-service-state-test",
                str(ORCHESTRATOR),
            ],
            env={
                **os.environ,
                "MOCK_STATE": state,
                "MOCK_STATUS": str(status),
            },
            capture_output=True,
            text=True,
            timeout=5,
        )

    def state(self, load="loaded", active="inactive",
              sub="dead", result="success"):
        return "\n".join((
            f"LoadState={load}",
            f"ActiveState={active}",
            f"SubState={sub}",
            f"Result={result}",
        ))

    def test_clean_stopped_service(self):
        result = self.validate(self.state())
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_reject_active_service(self):
        result = self.validate(
            self.state(active="active", sub="running"),
        )
        self.assertNotEqual(result.returncode, 0)

    def test_reject_transitional_service_states(self):
        for active, sub in (
            ("activating", "start"),
            ("deactivating", "stop"),
            ("reloading", "reload"),
        ):
            with self.subTest(active=active):
                result = self.validate(
                    self.state(active=active, sub=sub),
                )
                self.assertNotEqual(result.returncode, 0)

    def test_reject_failed_service(self):
        result = self.validate(
            self.state(active="failed", sub="failed"),
        )
        self.assertNotEqual(result.returncode, 0)

    def test_reject_missing_service(self):
        result = self.validate(self.state(load="not-found"))
        self.assertNotEqual(result.returncode, 0)

    def test_reject_unsuccessful_service_result(self):
        result = self.validate(self.state(result="exit-code"))
        self.assertNotEqual(result.returncode, 0)

    def test_reject_missing_service_property(self):
        result = self.validate(
            "LoadState=loaded\nActiveState=inactive\nSubState=dead",
        )
        self.assertNotEqual(result.returncode, 0)

    def test_reject_service_state_query_failure(self):
        result = self.validate(self.state(), status=1)
        self.assertNotEqual(result.returncode, 0)


class GuestAuthorizationTests(unittest.TestCase):
    def invoke(self, function, status=0):
        return subprocess.run(
            [
                "bash",
                "-c",
                """
source "$1"

status="$3"

timeout() {
    printf '%s\\n' "$@"
    return "$status"
}

"$2"
""",
                "guest-authorization-test",
                str(ORCHESTRATOR),
                function,
                str(status),
            ],
            capture_output=True,
            text=True,
            timeout=5,
        )

    def test_interactive_authorization_preserves_foreground(self):
        result = self.invoke("authorize_service_control")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            result.stdout.splitlines(),
            [
                "--foreground",
                "--kill-after=5s",
                "120s",
                "sudo",
                "-v",
            ],
        )

    def test_authorization_failure_is_propagated(self):
        result = self.invoke("authorize_service_control", 124)
        self.assertEqual(result.returncode, 124)


class GuestSequenceTests(unittest.TestCase):
    EXPECTED = [
        "service:start",
        "gateway:ready",
        "guest:guest.tap",
        "network:initial",
        "authorize:recovery",
        "recovery",
        "guest:guest-recovered.tap",
        "network:recovered",
        "shutdown-baseline:confirm",
        "network:shutdown",
        "authorize:shutdown",
        "service:stop",
        "service:verify",
    ]

    def run_sequence(self, failure="", mode="standard"):
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [
                    "bash",
                    "-c",
                    r"""
source "$1"

report_dir="$2"
failure="$3"
capacity_mode=0
if [[ "$4" == "capacity" ]]; then
    capacity_mode=1
fi

event() {
    printf 'EVENT:%s\n' "$1"

    if [[ "$failure" == "$1" ]]; then
        return 1
    fi
}

service_control() {
    event "service:$1"
}

guest_service_stopped() {
    event "service:verify"
}

wait_for_gateway() {
    event "gateway:ready"
}

run_guest_checks() {
    event "guest:${1##*/}"
}

network_probes() {
    event "network:$1"

    if [[ "$1" == "hold" ]]; then
        shift
        [[ "$1" == "--ready-file" ]] || return 99
        : >"$2"
    fi
}

authorization_count=0

authorize_service_control() {
    authorization_count=$((authorization_count + 1))

    if ((authorization_count == 1)); then
        event "authorize:recovery"
    else
        event "authorize:shutdown"
    fi
}

authorize_shutdown_probe() {
    event "shutdown-baseline:confirm"
}

sleep() {
    event "snapshot:wait"
}

bash() {
    [[ "$1" == "$ROOT/recovery.sh" ]] || return 99
    [[ "$RECOVERY_MANAGED" == "1" ]] || return 99
    [[ "$RECOVERY_TIMEOUT" == "120" ]] || return 99
    [[ "$ACCEPTANCE_REPORT" == "$report_dir/recovery.tap" ]] ||
        return 99

    event recovery

    cat >"$ACCEPTANCE_REPORT" <<'RECOVERY_REPORT'
TAP version 13
1..3
ok 1 - Initial gateway connectivity
ok 2 - Transport interruption
ok 3 - Gateway recovery
# Recovery observation: 2 seconds
RECOVERY_REPORT
}

trap cleanup EXIT
run_acceptance
""",
                    "guest-sequence-test",
                    str(ORCHESTRATOR),
                    directory,
                    failure,
                    mode,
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

    def test_capacity_sequence_holds_both_flows_before_recovery(self):
        result, events = self.run_sequence(mode="capacity")
        expected = [
            "service:start",
            "gateway:ready",
            "guest:guest.tap",
            "network:initial",
            "network:capacity",
            "network:hold",
            "snapshot:wait",
            "authorize:recovery",
            "recovery",
            "guest:guest-recovered.tap",
            "network:recovered",
            "shutdown-baseline:confirm",
            "network:shutdown",
            "authorize:shutdown",
            "service:stop",
            "service:verify",
        ]

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            [event for event in events if event != "snapshot:wait"],
            [event for event in expected if event != "snapshot:wait"],
        )
        hold_index = events.index("network:hold")
        self.assertTrue(
            any(
                index > hold_index and event == "snapshot:wait"
                for index, event in enumerate(events)
            )
        )

    def assert_failed_sequence(self, failure):
        result, events = self.run_sequence(failure)

        self.assertNotEqual(result.returncode, 0)

        index = self.EXPECTED.index(failure)

        self.assertEqual(
            events,
            self.EXPECTED[:index + 1] + ["service:stop", "service:verify"],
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

    def test_recovery_authorization_failure_cleanup(self):
        self.assert_failed_sequence("authorize:recovery")

    def test_shutdown_authorization_failure_cleanup(self):
        self.assert_failed_sequence("authorize:shutdown")

    def test_recovery_failure_cleanup(self):
        self.assert_failed_sequence("recovery")

    def test_recovered_guest_failure_cleanup(self):
        self.assert_failed_sequence("guest:guest-recovered.tap")

    def test_recovered_probe_failure_cleanup(self):
        self.assert_failed_sequence("network:recovered")

    def test_shutdown_baseline_authorization_failure_prevents_probe(self):
        self.assert_failed_sequence("shutdown-baseline:confirm")

    def test_shutdown_probe_failure_cleanup(self):
        self.assert_failed_sequence("network:shutdown")

    def test_service_stop_failure(self):
        result, events = self.run_sequence("service:stop")

        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(
            events,
            self.EXPECTED[:-1] + ["service:stop"],
        )
        self.assertIn(
            "Guest service cleanup failed",
            result.stderr,
        )
        self.assertNotIn(
            "PASS: Guest acceptance sequence completed.",
            result.stdout,
        )


    def test_service_stop_verification_failure(self):
        result, events = self.run_sequence("service:verify")

        self.assertNotEqual(result.returncode, 0)

        self.assertEqual(
            events,
            self.EXPECTED + ["service:stop", "service:verify"],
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
