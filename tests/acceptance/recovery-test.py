#!/usr/bin/env python3
"""Regression tests for managed guest recovery."""

import os
from pathlib import Path
import subprocess
import tempfile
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
