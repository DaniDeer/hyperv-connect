#!/usr/bin/env python3
"""Regression tests for guest acceptance orchestration."""

from pathlib import Path
import os
import signal
import subprocess
import tempfile
import time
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


class ShutdownCompletionEvidenceTests(unittest.TestCase):
    TOKEN = "0123456789abcdef0123456789abcdef"

    def validate(self, lines, token=None):
        with tempfile.TemporaryDirectory() as directory:
            Path(directory, "network-shutdown.log").write_text(lines)
            return subprocess.run(
                [
                    "bash", "-c",
                    'source "$1"; report_dir="$2"; read_shutdown_completion "${3:-' + self.TOKEN + '}"',
                    "shutdown-evidence-test", str(ORCHESTRATOR), directory,
                    token or self.TOKEN,
                ],
                capture_output=True,
                text=True,
                timeout=3,
            )

    def test_valid_completion_is_preserved(self):
        receipt = f"SHUTDOWN-COMPLETE {self.TOKEN} 2 2 66 246\n"
        result = self.validate(receipt)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(receipt.strip(), result.stdout)

    def test_missing_stale_duplicate_and_malformed_completion_fail(self):
        cases = (
            "",
            f"SHUTDOWN-COMPLETE {'0' * 32} 2 2 66 246\n",
            f"SHUTDOWN-COMPLETE {self.TOKEN} 2 2 66 246\n"
            f"SHUTDOWN-COMPLETE {self.TOKEN} 2 2 66 246\n",
            f"SHUTDOWN-COMPLETE {self.TOKEN} 0 2 66 246\n",
        )
        for content in cases:
            with self.subTest(content=content):
                self.assertNotEqual(self.validate(content).returncode, 0)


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

    def test_hold_probe_uses_default_dns_rcode_when_profile_omits_it(self):
        result, contents = self.invoke_wrapper(
            'GUEST_ADDRESS=192.0.2.2/24; '
            'TCP_ALLOWED_1=192.0.2.10:8080; '
            'TCP_ALLOWED_2=192.0.2.20:9090; '
            'TCP_DENIED=192.0.2.53:53; '
            'UDP_ECHO=192.0.2.1:9000; '
            'UDP_ALLOWED=192.0.2.54:53; '
            'UDP_DENIED=192.0.2.53:53; '
            'unset DNS_RCODE; '
            'python3() { printf "ARGS:%s\\n" "$*"; } '
            '; network_probes hold --ready-file /tmp/hold.ready'
        )

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--dns-rcode 3", result.stdout)
        self.assertIn("--ready-file /tmp/hold.ready", result.stdout)
        self.assertEqual(contents, result.stdout)


    def test_tcp_release_wait_argument_is_capacity_phase_only(self):
        for capacity in (0, 1):
            for phase in (
                "initial", "recovered", "capacity", "hold", "shutdown",
            ):
                with self.subTest(capacity=capacity, phase=phase):
                    result, _ = self.invoke_wrapper(
                        'GUEST_ADDRESS=192.0.2.2/24; '
                        'TCP_ALLOWED_1=192.0.2.10:8080; '
                        'TCP_ALLOWED_2=192.0.2.20:9090; '
                        'TCP_DENIED=192.0.2.53:53; '
                        'UDP_ECHO=192.0.2.1:9000; '
                        'UDP_ALLOWED=192.0.2.54:53; '
                        'UDP_DENIED=192.0.2.53:53; '
                        'GATEWAY_IP=192.0.2.1; '
                        'TEST_FQDN=gateway.example; '
                        'EXPECTED_IPV4=192.0.2.1; '
                        f'capacity_mode={capacity}; '
                        'python3() { printf "ARGS:%s\\n" "$*"; } '
                        f'; invoke_network_probes {phase}'
                    )

                    self.assertEqual(result.returncode, 0, result.stderr)

                    expected = bool(
                        capacity and phase in ("initial", "recovered")
                    )

                    self.assertEqual(
                        "--wait-for-tcp-release" in result.stdout.split(),
                        expected,
                    )


class ShutdownAuthorizationTests(unittest.TestCase):
    def authorize(self, input_text, timeout="300"):
        environment = os.environ.copy()
        environment["SHUTDOWN_AUTH_TIMEOUT"] = timeout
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
            env=environment,
        )

    def test_exact_yes_authorizes_shutdown_probe(self):
        result = self.authorize("0123456789abcdef0123456789abcdef\n")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_missing_or_invalid_authorization_fails_safely(self):
        for value in ("", "NO\n", "yes\n", "z" * 32 + "\n"):
            with self.subTest(value=value):
                result = self.authorize(value)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("network-shutdown", result.stdout)

    def test_operator_timeout_is_bounded(self):
        result = self.authorize("", timeout="0.1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("timed out", result.stderr)

    def test_delayed_valid_confirmation_is_accepted(self):
        result = self.authorize("0123456789abcdef0123456789abcdef\n")
        self.assertEqual(result.returncode, 0, result.stderr)


class RecoveryHoldOwnershipTests(unittest.TestCase):
    def run_cancellation_stage(
        self, stage, signal_name, second_stage=None, second_signal_name=None
    ):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            bindir = root / "bin"
            bindir.mkdir()
            fake_setsid = bindir / "setsid"
            fake_setsid.write_text("""#!/usr/bin/env bash
echo "$$" >"$SETSID_PID_FILE"
: >"$SETSID_READY_FILE"
exec sleep 60
""")
            fake_setsid.chmod(0o755)
            profile = root / "profile.env"
            profile.write_text("")
            env = os.environ.copy()
            env["PATH"] = f"{bindir}:{env['PATH']}"
            env["SETSID_PID_FILE"] = str(root / "setsid.pid")
            env["SETSID_READY_FILE"] = str(root / "setsid.ready")
            env["SIGNAL_STAGE"] = stage
            env["SIGNAL_NAME"] = signal_name
            env["SECOND_SIGNAL_STAGE"] = second_stage or ""
            env["SECOND_SIGNAL_NAME"] = second_signal_name or ""
            result = subprocess.run(
                [
                    "bash", "-c", r"""
source "$1"
ROOT="$(dirname "$1")"
profile="$2"
report_dir="$3/reports"
mkdir "$report_dir"
service_owned=1
service_control() { printf 'service-stop\n' >>"$report_dir/events"; }
guest_service_stopped() { return 0; }
trap 'cleanup "$?"' EXIT
trap 'handle_hold_signal INT' INT
trap 'handle_hold_signal TERM' TERM

inject_cancel() {
    local command="$BASH_COMMAND"
    local signal=""
    case "$SIGNAL_STAGE:$command" in
        pid:'hold_pid=$!'|pgid:'hold_pgid=$hold_pid'|registered:process_pending_hold_signal)
            if [[ "${FIRST_SIGNAL_SENT:-0}" == 0 ]]; then
                FIRST_SIGNAL_SENT=1
                signal="$SIGNAL_NAME"
            fi
            ;;
    esac
    case "$SECOND_SIGNAL_STAGE:$command" in
        pid:'hold_pid=$!'|pgid:'hold_pgid=$hold_pid'|registered:process_pending_hold_signal)
            if [[ -n "$SECOND_SIGNAL_STAGE" && "${SECOND_SIGNAL_SENT:-0}" == 0 ]]; then
                SECOND_SIGNAL_SENT=1
                signal="$SECOND_SIGNAL_NAME"
            fi
            ;;
    esac
    [[ -n "$signal" ]] || return 0
    trap - DEBUG
    if [[ "$SIGNAL_STAGE" == registered ]]; then
        for _ in {1..100}; do
            [[ -e "$SETSID_READY_FILE" ]] && break
            sleep .01
        done
        [[ -e "$SETSID_READY_FILE" ]]
    fi
    kill -s "$signal" "$BASHPID"
    if [[ -n "$SECOND_SIGNAL_STAGE" && "${SECOND_SIGNAL_SENT:-0}" == 0 ]]; then
        trap inject_cancel DEBUG
    fi
}

if [[ "$SIGNAL_STAGE" == before-launch ]]; then
    kill -s "$SIGNAL_NAME" "$BASHPID"
else
    set -T
    trap inject_cancel DEBUG
fi
start_recovery_hold "$report_dir/ready" "$report_dir/ready.release"
printf 'acceptance-success\n' >"$report_dir/success"
""",
                    "hold-cancellation-stage-test", str(ORCHESTRATOR), str(profile), directory,
                ],
                env=env,
                capture_output=True,
                text=True,
                timeout=5,
            )
            expected_status = 130 if signal_name == "INT" else 143
            self.assertEqual(result.returncode, expected_status, result.stderr)
            events_path = root / "reports/events"
            self.assertIn("service-stop", events_path.read_text())
            self.assertFalse((root / "reports/success").exists())
            child_path = root / "setsid.pid"
            if child_path.exists():
                child_pid = int(child_path.read_text())
                if Path(f"/proc/{child_pid}/stat").exists():
                    state = Path(f"/proc/{child_pid}/stat").read_text().split()[2]
                    self.assertEqual(state, "Z", "owned launch child survived cleanup")

    def test_cancellation_before_background_launch_runs_cleanup_without_launch(self):
        self.run_cancellation_stage("before-launch", "TERM")

    def test_cancellation_between_launch_and_pid_registration_is_deferred(self):
        self.run_cancellation_stage("pid", "INT")

    def test_cancellation_between_pid_and_process_group_registration_is_deferred(self):
        self.run_cancellation_stage("pgid", "TERM")

    def test_cancellation_after_registration_before_group_creation_is_processed(self):
        self.run_cancellation_stage("registered", "INT")

    def test_first_int_wins_over_term_at_registration_dispatch(self):
        self.run_cancellation_stage("pgid", "INT", "registered", "TERM")

    def test_first_term_wins_over_int_at_registration_dispatch(self):
        self.run_cancellation_stage("pgid", "TERM", "registered", "INT")

    def test_cleanup_terminates_child_before_process_group_is_established(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            bindir = root / "bin"
            bindir.mkdir()
            fake_setsid = bindir / "setsid"
            fake_setsid.write_text("""#!/usr/bin/env bash
echo "$$" >"$SETSID_PID_FILE"
: >"$SETSID_READY_FILE"
exec sleep 60
""")
            fake_setsid.chmod(0o755)
            profile = root / "profile.env"
            profile.write_text("")
            env = os.environ.copy()
            env["PATH"] = f"{bindir}:{env['PATH']}"
            env["SETSID_PID_FILE"] = str(root / "setsid.pid")
            env["SETSID_READY_FILE"] = str(root / "setsid.ready")
            result = subprocess.run(
                [
                    "bash", "-c", r"""
source "$1"
ROOT="$(dirname "$1")"
profile="$2"
report_dir="$3/reports"
mkdir "$report_dir"
service_owned=1
service_control() { :; }
guest_service_stopped() { return 0; }
start_recovery_hold "$report_dir/ready" "$report_dir/ready.release"
for _ in {1..100}; do
    [[ -e "$SETSID_READY_FILE" ]] && break
    sleep .01
done
[[ -e "$SETSID_READY_FILE" ]]
child_pid="$(cat "$SETSID_PID_FILE")"
kill -0 "$child_pid"
stop_owned_hold
if kill -0 "$child_pid" 2>/dev/null; then
    state="$(ps -o stat= -p "$child_pid" 2>/dev/null || true)"
    [[ "${state:0:1}" == Z ]] || exit 1
fi
""",
                    "hold-startup-cleanup-test", str(ORCHESTRATOR), str(profile), directory,
                ],
                env=env,
                capture_output=True,
                text=True,
                timeout=5,
            )
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_service_cleanup_is_attempted_when_group_cleanup_fails(self):
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [
                    "bash", "-c", r"""
source "$1"
report_dir="$2/reports"
mkdir "$report_dir"
service_owned=1
hold_pid=999999
hold_pgid=999999
stop_owned_hold() { return 1; }
service_control() { printf 'attempted\n' >"$report_dir/service-cleanup"; }
guest_service_stopped() { return 0; }
trap 'cleanup "$?"' EXIT
exit 0
""",
                    "cleanup-order-test", str(ORCHESTRATOR), directory,
                ],
                capture_output=True,
                text=True,
                timeout=3,
            )
            self.assertEqual(result.returncode, 1)
            self.assertEqual(
                (Path(directory) / "reports/service-cleanup").read_text(),
                "attempted\n",
            )

    def test_repeated_signals_do_not_interrupt_bounded_cleanup(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            env = os.environ.copy()
            env["HOLD_PID_FILE"] = str(root / "hold.pid")
            env["HOLD_TERM_SENT"] = str(root / "hold-term-sent")
            env["SERVICE_STOP_ENTERED"] = str(root / "service-stop-entered")
            env["SERVICE_VERIFIED"] = str(root / "service-verified")
            script = r"""
source "$1"
report_dir="$2/reports"
mkdir "$report_dir"
service_owned=1

kill() {
    if [[ "${1:-}" == "-TERM" && "${2:-}" == "--" ]]; then
        : >"$HOLD_TERM_SENT"
    fi
    builtin kill "$@"
}

service_control() {
    : >"$SERVICE_STOP_ENTERED"
    sleep .3
    printf 'service-stop\n' >>"$report_dir/events"
}
guest_service_stopped() {
    : >"$SERVICE_VERIFIED"
    return 0
}

trap 'cleanup "$?"' EXIT
trap 'handle_hold_signal INT' INT
trap 'handle_hold_signal TERM' TERM
setsid bash -c 'trap "" TERM; printf "%s\n" "$$" >"$HOLD_PID_FILE"; exec sleep 60' &
hold_pid=$!
hold_pgid=$hold_pid
for _ in {1..100}; do
    [[ -e "$HOLD_PID_FILE" ]] && break
    sleep .01
done
[[ -e "$HOLD_PID_FILE" ]]
builtin kill -INT "$BASHPID"
"""
            process = subprocess.Popen(
                ["bash", "-c", script, "repeat-signal-cleanup-test",
                 str(ORCHESTRATOR), directory],
                env=env,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            hold_pid = None
            hold_start_time = None

            def running_owned_hold():
                if hold_pid is None or hold_start_time is None:
                    return False
                stat = Path(f"/proc/{hold_pid}/stat")
                try:
                    text = stat.read_text()
                    fields = text[text.rfind(")") + 2:].split()
                    return (
                        fields[0] != "Z"
                        and int(fields[2]) == hold_pid
                        and fields[19] == hold_start_time
                    )
                except (OSError, IndexError, ValueError):
                    return False

            def wait_for(path):
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline:
                    if path.exists():
                        return
                    if process.poll() is not None:
                        stdout, stderr = process.communicate()
                        self.fail(
                            f"runner exited before {path.name}: "
                            f"status={process.returncode}, stdout={stdout}, "
                            f"stderr={stderr}"
                        )
                    time.sleep(.01)
                self.fail(f"timed out waiting for {path.name}")

            try:
                hold_term_sent = Path(env["HOLD_TERM_SENT"])
                service_stop_entered = Path(env["SERVICE_STOP_ENTERED"])
                wait_for(Path(env["HOLD_PID_FILE"]))
                hold_pid = int(Path(env["HOLD_PID_FILE"]).read_text())
                initial_stat = Path(f"/proc/{hold_pid}/stat").read_text()
                hold_start_time = initial_stat[initial_stat.rfind(")") + 2:].split()[19]
                wait_for(hold_term_sent)
                os.kill(process.pid, signal.SIGTERM)
                os.kill(process.pid, signal.SIGINT)

                wait_for(service_stop_entered)
                os.kill(process.pid, signal.SIGTERM)
                os.kill(process.pid, signal.SIGINT)
                stdout, stderr = process.communicate(timeout=8)
            finally:
                if process.poll() is None:
                    try:
                        os.kill(process.pid, signal.SIGTERM)
                    except ProcessLookupError:
                        pass
                    try:
                        process.communicate(timeout=6)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.communicate(timeout=2)
                if running_owned_hold():
                    os.killpg(hold_pid, signal.SIGKILL)

            self.assertEqual(process.returncode, 130, stderr)
            self.assertIn("service-stop", (root / "reports/events").read_text())
            self.assertTrue(Path(env["SERVICE_VERIFIED"]).exists())
            stat = Path(f"/proc/{hold_pid}/stat")
            self.assertFalse(stat.exists(), f"owned hold process {hold_pid} survived")

    def test_failure_cleanup_stops_owned_process_group_and_then_service(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            profile = root / "profile.env"
            profile.write_text("""\
GUEST_INTERFACE=hvconnect0
GUEST_ADDRESS=192.168.127.2/24
GATEWAY_IP=192.168.127.1
GATEWAY_NAME=gateway.test
TEST_FQDN=server.test
EXPECTED_IPV4=192.0.2.10
TCP_ALLOWED_1=192.0.2.10:8080
TCP_ALLOWED_2=192.0.2.20:9090
TCP_DENIED=192.0.2.53:53
UDP_ECHO=192.168.127.1:9000
UDP_ALLOWED=192.0.2.54:53
UDP_DENIED=192.0.2.53:53
DNS_RCODE=3
""")
            bindir = root / "bin"
            bindir.mkdir()
            fake = bindir / "python3"
            fake.write_text("""#!/usr/bin/env bash
set -e
ready_file=""
release_file=""
for arg in "$@"; do
  if [[ "$previous" == "--ready-file" ]]; then ready_file="$arg"; fi
  if [[ "$previous" == "--release-file" ]]; then release_file="$arg"; fi
  previous="$arg"
done
[[ "$release_file" == "$ready_file.release" ]] || exit 99
sleep 60 >/dev/null 2>&1 &
echo "$!" >"$CHILD_PID_FILE"
echo "$$" >"$PROBE_PID_FILE"
: >"$ready_file"
wait
""")
            fake.chmod(0o755)
            tee = bindir / "tee"
            tee.write_text("""#!/usr/bin/env bash
echo "$$" >"$TEE_PID_FILE"
exec /usr/bin/tee "$@"
""")
            tee.chmod(0o755)
            env = os.environ.copy()
            env["PATH"] = f"{bindir}:{env['PATH']}"
            env["CHILD_PID_FILE"] = str(root / "child.pid")
            env["PROBE_PID_FILE"] = str(root / "probe.pid")
            env["TEE_PID_FILE"] = str(root / "tee.pid")
            env["UNRELATED_PID_FILE"] = str(root / "unrelated.pid")
            result = subprocess.run(
                [
                    "bash", "-c", r"""
source "$1"
profile="$2"
report_dir="$3"
service_owned=1
sleep 60 >/dev/null 2>&1 &
echo "$!" >"$UNRELATED_PID_FILE"
service_control() {
    if kill -0 "$(cat "$UNRELATED_PID_FILE")" 2>/dev/null; then
        printf 'unrelated-alive\n' >>"$report_dir/events"
    fi
    printf 'service-stop\n' >>"$report_dir/events"
}
guest_service_stopped() { return 0; }
mkdir "$report_dir"
trap 'cleanup "$?"' EXIT
start_recovery_hold "$report_dir/ready" "$report_dir/ready.release"
for _ in {1..100}; do
    [[ -e "$report_dir/ready" && -e "$TEE_PID_FILE" ]] && break
    sleep .02
done
[[ -e "$report_dir/ready" && -e "$TEE_PID_FILE" ]]
exit 19
""",
                    "hold-owner-test", str(ORCHESTRATOR), str(profile), str(root / "reports"),
                ],
                env=env,
                capture_output=True,
                text=True,
                timeout=8,
            )
            if (root / "unrelated.pid").exists():
                try:
                    os.kill(int((root / "unrelated.pid").read_text()), 15)
                except ProcessLookupError:
                    pass
            self.assertEqual(result.returncode, 19, result.stderr)
            owned_pids = [int((root / name).read_text()) for name in (
                "child.pid", "probe.pid", "tee.pid",
            )]
            events = (root / "reports/events").read_text()
            self.assertIn("service-stop", events)
            self.assertIn("unrelated-alive", events)
            import time
            for _ in range(100):
                alive = []
                for pid in owned_pids:
                    stat = Path(f"/proc/{pid}/stat")
                    if stat.exists() and stat.read_text().split()[2] != "Z":
                        alive.append(pid)
                if not alive:
                    break
                time.sleep(0.02)
            self.assertFalse(alive, f"Owned processes still running: {alive}")

            env["CHILD_PID_FILE"] = str(root / "child-interrupt.pid")
            env["PROBE_PID_FILE"] = str(root / "probe-interrupt.pid")
            env["TEE_PID_FILE"] = str(root / "tee-interrupt.pid")
            interrupted = subprocess.run(
                [
                    "bash", "-c", r"""
source "$1"
profile="$2"
report_dir="$3"
service_owned=1
service_control() { printf 'service-stop\n' >>"$report_dir/events"; }
guest_service_stopped() { return 0; }
mkdir "$report_dir"
trap 'cleanup "$?"' EXIT
trap 'handle_hold_signal INT' INT
trap 'handle_hold_signal TERM' TERM
start_recovery_hold "$report_dir/ready" "$report_dir/ready.release"
for _ in {1..100}; do
    [[ -e "$report_dir/ready" && -e "$TEE_PID_FILE" ]] && break
    sleep .02
done
[[ -e "$report_dir/ready" && -e "$TEE_PID_FILE" ]]
kill -INT "$$"
""",
                    "hold-interrupt-test", str(ORCHESTRATOR), str(profile), str(root / "interrupt-reports"),
                ],
                env=env,
                capture_output=True,
                text=True,
                timeout=8,
            )
            self.assertEqual(interrupted.returncode, 130, interrupted.stderr)
            self.assertIn("service-stop", (root / "interrupt-reports/events").read_text())
            interrupted_pids = [int((root / name).read_text()) for name in (
                "child-interrupt.pid", "probe-interrupt.pid", "tee-interrupt.pid",
            )]
            live = []
            for pid in interrupted_pids:
                stat = Path(f"/proc/{pid}/stat")
                if stat.exists() and stat.read_text().split()[2] != "Z":
                    live.append(pid)
            self.assertFalse(live, f"Processes survived interruption cleanup: {live}")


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

start_recovery_hold() {
    [[ "$1" == "$report_dir/recovery-hold.ready" ]] || return 99
    [[ "$2" == "$report_dir/recovery-hold.release" ]] || return 99
    event network:hold
    : >"$1"
}

wait_owned_hold() {
    event "hold:complete"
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
    SHUTDOWN_RECEIPT_TOKEN=0123456789abcdef0123456789abcdef
}

read_shutdown_completion() {
    printf 'SHUTDOWN-COMPLETE %s 1 1 40 80\n' "$1"
}

sleep() {
    event "snapshot:wait"
}

bash() {
    [[ "$1" == "$ROOT/recovery.sh" ]] || return 99
    [[ "$RECOVERY_MANAGED" == "1" ]] || return 99
    [[ "$RECOVERY_TIMEOUT" == "120" ]] || return 99

    if ((capacity_mode == 1)); then
        [[ "$RECOVERY_HOLD_RELEASE_FILE" == "$report_dir/recovery-hold.release" ]] ||
            return 99
    else
        [[ -z "$RECOVERY_HOLD_RELEASE_FILE" ]] || return 99
    fi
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

trap 'cleanup "$?"' EXIT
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
            "hold:complete",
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

    def test_capacity_hold_completion_failure_prevents_recovered_probes(self):
        result, events = self.run_sequence(
            failure="hold:complete", mode="capacity",
        )

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("hold:complete", events)
        self.assertIn("service:stop", events)
        self.assertIn("service:verify", events)
        self.assertNotIn("guest:guest-recovered.tap", events)
        self.assertNotIn("network:recovered", events)
        self.assertNotIn("network:shutdown", events)
        self.assertNotIn(
            "PASS: Guest acceptance sequence completed.",
            result.stdout,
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
