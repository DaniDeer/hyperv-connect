#!/usr/bin/env python3
"""Regression tests for managed guest recovery."""

import os
from pathlib import Path
import subprocess
import tempfile
import threading
import time
import unittest


RECOVERY = Path(__file__).resolve().with_name("recovery.sh")


class RecoveryTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)

        self.root = Path(directory.name)
        self.report = self.root / "recovery.tap"
        self.state = self.root / "service-state"
        self.calls = self.root / "service-calls"

        self.state.write_text("active")
        self.calls.write_text("")

        self.env = os.environ.copy()
        self.env.update({
            "PATH": f"{self.root}:{os.environ['PATH']}",
            "RECOVERY_MANAGED": "1",
            "RECOVERY_TIMEOUT": "2",
            "ACCEPTANCE_REPORT": str(self.report),
            "MOCK_STATE": str(self.state),
            "MOCK_CALLS": str(self.calls),
            "MOCK_SCENARIO": "success",
        })

        self.mock("sudo", r'''
test "$1" = "-n" || exit 99
shift

if [[ "$1" == "-v" ]]; then
    [[ "$MOCK_SCENARIO" != "sudo-failure" ]]
    exit $?
fi

exec "$@"
''')

        self.mock("systemctl", r'''
case "$1" in
    is-active)
        [[ "$(cat "$MOCK_STATE")" == "active" ]]
        ;;
    stop)
        echo stop >> "$MOCK_CALLS"
        printf inactive > "$MOCK_STATE"

        [[ "$MOCK_SCENARIO" != "stop-failure" ]]
        ;;
    start)
        echo start >> "$MOCK_CALLS"

        if [[ "$MOCK_SCENARIO" == "start-failure" ]]; then
            exit 1
        fi

        if [[ "$MOCK_SCENARIO" == "slow-start" ]] &&
            [[ "$(grep -c '^start$' "$MOCK_CALLS")" == "1" ]]; then
            sleep 4
        fi

        printf active > "$MOCK_STATE"
        ;;
    *)
        exit 99
        ;;
esac
''')

        self.mock("curl", r'''
if [[ "$MOCK_SCENARIO" == "initial-failure" ]]; then
    exit 7
fi

if [[ "$MOCK_SCENARIO" == "no-interruption" ]]; then
    printf 'PASS: native TCP networking'
    exit 0
fi

if [[ "$(cat "$MOCK_STATE")" != "active" ]]; then
    exit 7
fi

if [[ "$MOCK_SCENARIO" == "recovery-failure" ]] &&
    grep -qx start "$MOCK_CALLS"; then
    exit 7
fi

if [[ "$MOCK_SCENARIO" == "late-response" ]] &&
    grep -qx start "$MOCK_CALLS"; then
    sleep 3
fi

printf 'PASS: native TCP networking'
''')

    def mock(self, name, body):
        path = self.root / name
        path.write_text("#!/usr/bin/env bash\n" + body)
        path.chmod(0o700)

    def run_recovery(self, scenario="success"):
        self.env["MOCK_SCENARIO"] = scenario

        return subprocess.run(
            ["bash", str(RECOVERY)],
            env=self.env,
            capture_output=True,
            text=True,
            timeout=15,
        )

    def assert_calls(self, *expected):
        self.assertEqual(
            self.calls.read_text().splitlines(),
            list(expected),
        )

    def test_managed_recovery(self):
        result = self.run_recovery()

        self.assertEqual(result.returncode, 0, result.stdout)
        self.assert_calls("stop", "start")
        self.assertEqual(self.state.read_text(), "active")

        report = self.report.read_text()
        self.assertIn("ok 1 - Initial gateway connectivity", report)
        self.assertIn("ok 2 - Transport interruption", report)
        self.assertIn("ok 3 - Gateway recovery", report)
        self.assertNotIn("not ok", report)
        self.assertNotIn("# SKIP", report)

    def test_recovery_hold_release_precedes_service_restart(self):
        release = self.root / "recovery-hold.release"
        acknowledgement = self.root / "recovery-hold.release.ack"

        self.env["RECOVERY_HOLD_RELEASE_FILE"] = str(release)
        self.env["RECOVERY_TIMEOUT"] = "5"

        # Reject a service restart unless the simulated hold has
        # acknowledged closure of its owned sockets.
        systemctl = self.root / "systemctl"
        script = systemctl.read_text()
        anchor = '        echo start >> "$MOCK_CALLS"'

        self.assertEqual(script.count(anchor), 1)

        script = script.replace(
            anchor,
            '        if [[ ! -f "${RECOVERY_HOLD_RELEASE_FILE}.ack" ]]; then\n'
            '            echo premature-start >> "$MOCK_CALLS"\n'
            '            exit 98\n'
            '        fi\n'
            + anchor,
            1,
        )
        systemctl.write_text(script)

        cancel = threading.Event()
        observed = []

        def simulated_hold():
            deadline = time.monotonic() + 10

            while not cancel.is_set() and time.monotonic() < deadline:
                if release.exists():
                    observed.append(self.state.read_text())
                    observed.extend(self.calls.read_text().splitlines())
                    acknowledgement.write_text("released\n")
                    return

                cancel.wait(0.01)

        worker = threading.Thread(target=simulated_hold)
        worker.start()

        try:
            result = self.run_recovery()
        finally:
            cancel.set()
            worker.join(timeout=2)

        self.assertFalse(worker.is_alive())
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(observed, ["inactive", "stop"])
        self.assert_calls("stop", "start")
        self.assertEqual(self.state.read_text(), "active")

        report = self.report.read_text()
        self.assertIn("ok 2 - Transport interruption", report)
        self.assertIn("ok 3 - Gateway recovery", report)
        self.assertNotIn("not ok", report)

    def test_missing_or_invalid_hold_acknowledgement_fails_recovery(self):
        for invalid_ack in (False, True):
            with self.subTest(invalid_ack=invalid_ack):
                release = self.root / "recovery-hold.release"
                acknowledgement = Path(str(release) + ".ack")

                self.env["RECOVERY_HOLD_RELEASE_FILE"] = str(release)
                self.env["RECOVERY_TIMEOUT"] = "2"

                cancel = threading.Event()

                def simulated_hold():
                    while not cancel.is_set():
                        if release.exists():
                            acknowledgement.write_text("invalid\n")
                            return
                        cancel.wait(0.01)

                worker = None
                if invalid_ack:
                    worker = threading.Thread(target=simulated_hold)
                    worker.start()

                try:
                    result = self.run_recovery()
                finally:
                    cancel.set()
                    if worker is not None:
                        worker.join(timeout=2)

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(
                    "Recovery hold release acknowledgement timeout",
                    result.stderr,
                )
                self.assertIn(
                    "not ok 3 - Gateway recovery",
                    self.report.read_text(),
                )
                self.assertIn(
                    "Attempting guest service restoration",
                    result.stdout + result.stderr,
                )

                # Restoration is permitted on failure but cannot
                # turn the failed recovery into successful evidence.
                self.assert_calls("stop", "start")
                self.assertEqual(self.state.read_text(), "active")

                if invalid_ack:
                    self.assertEqual(
                        acknowledgement.read_text(), "invalid\n",
                    )
                    acknowledgement.unlink()
                else:
                    self.assertFalse(acknowledgement.exists())

                release.unlink()
                self.report.unlink()
                self.calls.write_text("")

    def test_stale_hold_release_evidence_prevents_service_control(self):
        release = self.root / "recovery-hold.release"
        acknowledgement = Path(str(release) + ".ack")

        self.env["RECOVERY_HOLD_RELEASE_FILE"] = str(release)

        for stale in (release, acknowledgement):
            with self.subTest(stale=stale.name):
                stale.write_text("pre-existing\n")

                result = self.run_recovery()

                self.assertEqual(result.returncode, 2)
                self.assertIn(
                    "Recovery hold release evidence already exists",
                    result.stderr,
                )
                self.assert_calls()
                self.assertEqual(self.state.read_text(), "active")
                self.assertFalse(self.report.exists())
                self.assertEqual(stale.read_text(), "pre-existing\n")

                stale.unlink()

    def test_initial_connectivity_failure(self):
        result = self.run_recovery("initial-failure")

        self.assertEqual(result.returncode, 1)
        self.assert_calls()
        self.assertIn(
            "not ok 1",
            self.report.read_text(),
        )

    def test_stop_failure_restores_service(self):
        result = self.run_recovery("stop-failure")

        self.assertEqual(result.returncode, 1)
        self.assert_calls("stop", "start")
        self.assertEqual(self.state.read_text(), "active")

    def test_missing_interruption_restores_service(self):
        result = self.run_recovery("no-interruption")

        self.assertEqual(result.returncode, 1)
        self.assert_calls("stop", "start")
        self.assertEqual(self.state.read_text(), "active")
        self.assertIn("not ok 2", self.report.read_text())

    def test_start_failure_attempts_restoration(self):
        result = self.run_recovery("start-failure")

        self.assertEqual(result.returncode, 1)
        self.assert_calls("stop", "start", "start")
        self.assertIn("restoration failed", result.stderr)
        self.assertIn("not ok 3", self.report.read_text())

    def test_recovery_timeout(self):
        result = self.run_recovery("recovery-failure")

        self.assertEqual(result.returncode, 1)
        self.assert_calls("stop", "start")
        self.assertIn("not ok 3", self.report.read_text())

    def test_slow_service_start_respects_recovery_timeout(self):
        result = self.run_recovery("slow-start")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assert_calls("stop", "start", "start")
        self.assertEqual(self.state.read_text(), "active")

        self.assertIn(
            "not ok 3 - Gateway recovery",
            self.report.read_text(),
        )

    def test_late_gateway_response_is_not_success(self):
        result = self.run_recovery("late-response")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assert_calls("stop", "start")

        report = self.report.read_text().splitlines()

        self.assertIn("not ok 3 - Gateway recovery", report)
        self.assertNotIn("ok 3 - Gateway recovery", report)

    def test_missing_sudo_authorization(self):
        result = self.run_recovery("sudo-failure")

        self.assertEqual(result.returncode, 2)
        self.assert_calls()
        self.assertFalse(self.report.exists())

    def test_inactive_service(self):
        self.state.write_text("inactive")

        result = self.run_recovery()

        self.assertEqual(result.returncode, 2)
        self.assert_calls()
        self.assertFalse(self.report.exists())

    def test_existing_report_is_preserved(self):
        self.report.write_text("existing evidence")

        result = self.run_recovery()

        self.assertEqual(result.returncode, 2)
        self.assert_calls()
        self.assertEqual(
            self.report.read_text(),
            "existing evidence",
        )

    def test_invalid_mode(self):
        self.env["RECOVERY_MANAGED"] = "invalid"

        result = self.run_recovery()

        self.assertEqual(result.returncode, 2)
        self.assert_calls()

    def test_manual_mode_does_not_control_service(self):
        self.env["RECOVERY_MANAGED"] = "0"

        result = self.run_recovery("no-interruption")

        self.assertEqual(result.returncode, 1)
        self.assert_calls()


if __name__ == "__main__":
    unittest.main(verbosity=2)
