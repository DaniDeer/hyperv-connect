#!/usr/bin/env bash

set -euo pipefail

export LC_ALL=C

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
service="hyperv-connect.service"
service_owned=0
hold_pid=""
hold_pgid=""
hold_launching=0
cancellation_signal=""
cleanup_active=0
capacity_mode=0

die() {
    printf '[FAIL] %s\n' "$*" >&2
    exit 1
}

section() {
    printf '\n=== %s ===\n' "$1"
}

authorize_service_control() {
    # Interactive sudo must retain foreground terminal access.
    timeout --foreground --kill-after=5s 120s sudo -v
}

service_control() {
    timeout --kill-after=5s 30s sudo -n systemctl "$1" "$service"
}

guest_service_stopped() {
    local state

    state="$(timeout --kill-after=5s 10s systemctl show "$service" \
        -p LoadState \
        -p ActiveState \
        -p SubState \
        -p Result)" || return 1

    grep -Fxq 'LoadState=loaded' <<<"$state" &&
        grep -Fxq 'ActiveState=inactive' <<<"$state" &&
        grep -Fxq 'SubState=dead' <<<"$state" &&
        grep -Fxq 'Result=success' <<<"$state"
}

# Invoked indirectly by the EXIT trap.
# shellcheck disable=SC2329
cleanup() {
    cleanup_active=1
    # Ignore later terminal signals so they cannot interrupt bounded cleanup.
    trap '' INT TERM
    trap - EXIT
    local status="$1"
    if [[ -n "$hold_pid" ]] && ! stop_owned_hold; then
        printf '[FAIL] Recovery hold process-group cleanup failed\n' >&2
        status=1
    fi

    # Probe cleanup must not prevent service cleanup from being attempted.
    if ((service_owned == 1)); then
        if ! service_control stop || ! guest_service_stopped; then
            printf '[FAIL] Guest service cleanup failed\n' >&2
            status=1
        else
            service_owned=0
        fi
    fi

    exit "$status"
}

wait_for_gateway() {
    local deadline=$((SECONDS + 120))
    local response

    while ((SECONDS < deadline)); do
        if systemctl is-active --quiet "$service" &&
            response="$(curl \
                --noproxy '*' \
                --fail \
                --silent \
                --connect-timeout 1 \
                --max-time 2 \
                "http://${GATEWAY_IP}:8080/")" &&
            [[ "$response" == "PASS: native TCP networking" ]]; then

            printf '[PASS] Gateway connectivity ready\n'
            return 0
        fi

        sleep 1
    done

    die "Gateway readiness timeout"
}

invoke_network_probes() {
    local phase="$1"
    shift
    local dns_rcode="${DNS_RCODE:-3}"

    local local_capacity_args=()
    if [[ "$phase" == "capacity" ]]; then
        local_capacity_args=(
            --gateway "$GATEWAY_IP"
            --local-dns-name "$TEST_FQDN"
            --expected-ipv4 "$EXPECTED_IPV4"
        )
    fi

    local tcp_release_args=()
    if ((capacity_mode == 1)) && [[ "$phase" == "initial" || "$phase" == "recovered" ]]; then
        tcp_release_args=(--wait-for-tcp-release)
    fi

    python3 -B "$ROOT/network-probes.py" "$phase" \
        --source "${GUEST_ADDRESS%/*}" \
        --tcp-allowed "$TCP_ALLOWED_1" \
        --tcp-allowed "$TCP_ALLOWED_2" \
        --tcp-denied "$TCP_DENIED" \
        --udp-echo "$UDP_ECHO" \
        --udp-allowed "$UDP_ALLOWED" \
        --udp-denied "$UDP_DENIED" \
        --dns-rcode "$dns_rcode" \
        "${local_capacity_args[@]}" "${tcp_release_args[@]}" "$@"
}

network_probes() {
    local phase="$1"
    shift

    PYTHONUNBUFFERED=1 invoke_network_probes "$phase" "$@" 2>&1 |
        tee "$report_dir/network-${phase}.log"
}

start_recovery_hold() {
    local ready_file="$1"
    local release_file="$2"

    # Signal handlers defer cancellation until both ownership identifiers are
    # registered. A DEBUG trap or ordinary scheduling can otherwise deliver a
    # signal in the fork-to-assignment gap after the background child exists.
    hold_launching=1
    # shellcheck disable=SC2016
    setsid bash -c '
        set -euo pipefail
        # shellcheck disable=SC1090,SC1091
        source "$1"
        source "$2/run-guest.sh"
        profile="$1"
        report_dir="$3"
        capacity_mode=0
        network_probes hold --ready-file "$4" --release-file "$5"
    ' recovery-hold "$profile" "$ROOT" "$report_dir" "$ready_file" "$release_file" &
    hold_pid=$!
    hold_pgid=$hold_pid
    hold_launching=0
    process_pending_hold_signal
}

handle_hold_signal() {
    local signal="$1"

    if ((cleanup_active == 1)); then
        return 0
    fi

    [[ -n "$cancellation_signal" ]] || cancellation_signal="$signal"
    ((hold_launching == 0)) || return 0

    exit_for_cancellation
}

exit_for_cancellation() {
    case "$cancellation_signal" in
        INT)
            cleanup_active=1
            exit 130
            ;;
        TERM)
            cleanup_active=1
            exit 143
            ;;
        *) return 0 ;;
    esac
}

process_pending_hold_signal() {
    [[ -n "$cancellation_signal" ]] || return 0
    exit_for_cancellation
}

stop_owned_hold() {
    local deadline remaining=0

    [[ -n "$hold_pid" ]] || return 0
    if hold_processes_running; then
        kill -TERM -- "-$hold_pgid" 2>/dev/null || true
        # During the short startup window, setsid may not yet have created the
        # owned process group. Signal its known direct child as well.
        kill -TERM "$hold_pid" 2>/dev/null || true
        deadline=$((SECONDS + 3))
        while hold_processes_running && ((SECONDS < deadline)); do
            sleep 0.05
        done
        if hold_processes_running; then
            kill -KILL -- "-$hold_pgid" 2>/dev/null || true
            kill -KILL "$hold_pid" 2>/dev/null || true
        fi
    fi
    wait "$hold_pid" 2>/dev/null || true
    deadline=$((SECONDS + 1))
    while owned_hold_running && ((SECONDS < deadline)); do
        sleep 0.05
    done
    owned_hold_running && remaining=1
    hold_pid=""
    hold_pgid=""
    ((remaining == 0))
}

hold_child_running() {
    local state

    [[ -n "$hold_pid" ]] || return 1
    kill -0 "$hold_pid" 2>/dev/null || return 1
    state="$(ps -o stat= -p "$hold_pid" 2>/dev/null)" || return 0
    [[ -n "$state" && "${state:0:1}" != Z ]]
}

hold_processes_running() {
    hold_child_running || owned_hold_running
}

owned_hold_running() {
    local snapshot

    # Inspection failure is conservative: keep ownership, attempt termination,
    # then report cleanup failure rather than claim that the group is empty.
    snapshot="$(ps -eo pgid=,stat=)" || return 0
    awk -v group="$hold_pgid" \
        '$1 == group && $2 !~ /^Z/ { running=1 } END { exit !running }' \
        <<<"$snapshot"
}

wait_owned_hold() {
    local result=0 pid="$hold_pid" pgid="$hold_pgid"
    wait "$hold_pid" || result=$?
    hold_pid=""
    hold_pgid="$pgid"
    if [[ -n "$pgid" ]] && owned_hold_running; then
        hold_pid="$pid"
        stop_owned_hold || true
        return 1
    fi
    hold_pgid=""
    return "$result"
}

authorize_shutdown_probe() {
    local response

    printf '[WAIT] Waiting up to 300 seconds for the host shutdown nonce.\n'
    printf 'Enter the exact nonce printed after the host captured its fresh inactive baseline: '
    IFS= read -r -t "${SHUTDOWN_AUTH_TIMEOUT:-300}" response || die "Shutdown probe authorization was missing or timed out"
    [[ "$response" =~ ^[a-f0-9]{32}$ ]] || die "Shutdown probe authorization nonce is invalid"
    SHUTDOWN_RECEIPT_TOKEN="$response"
}

read_shutdown_completion() {
    local token="$1" line

    line="$(awk -v token="$token" '$1 == "SHUTDOWN-COMPLETE" && $2 == token { found=$0; count++ } END { if (count != 1) exit 1; print found }' "$report_dir/network-shutdown.log")" ||
        die "Missing, duplicate, or malformed shutdown completion evidence"
    [[ "$line" =~ ^SHUTDOWN-COMPLETE\ ${token}\ ([1-9][0-9]*)\ ([1-9][0-9]*)\ ([1-9][0-9]*)\ ([1-9][0-9]*)$ ]] ||
        die "Invalid shutdown completion evidence"
    printf '%s\n' "$line"
}

validate_guest_report() {
    local report="$1"

    if ! diff -q -- "$report" - >/dev/null <<'EXPECTED_GUEST_REPORT'; then
TAP version 13
ok 1 - Guest interface exists
ok 2 - Expected guest IPv4 address
ok 3 - Default route through gateway
ok 4 - Local HTTP service
ok 5 - Local DNS over UDP
ok 6 - Local DNS over TCP
ok 7 - Default system resolver
ok 8 - Host DNS over UDP
ok 9 - Host DNS over TCP
ok 10 - Host DNS through system resolver
ok 11 - External TCP: no authorized endpoint configured # SKIP
ok 12 - Negative TCP policy: no test endpoint configured # SKIP
1..12
EXPECTED_GUEST_REPORT
        die "Invalid or incomplete guest acceptance evidence"
    fi

    printf '[PASS] Guest TAP evidence validated\n'
}

validate_recovery_report() {
    python3 -B - "$1" <<'PYTHON'
import re
import sys
from pathlib import Path

lines = Path(sys.argv[1]).read_text().splitlines()

expected = [
    "TAP version 13",
    "1..3",
    "ok 1 - Initial gateway connectivity",
    "ok 2 - Transport interruption",
    "ok 3 - Gateway recovery",
]

if (
    len(lines) != 6
    or lines[:5] != expected
    or not re.fullmatch(
        r"# Recovery observation: [0-9]+ seconds", lines[5]
    )
):
    sys.exit("[FAIL] Invalid recovery acceptance evidence")

print("[PASS] Recovery TAP evidence validated")
PYTHON
}

validate_guest_profile() {
    python3 -B - <<'PYTHON'
import ipaddress
import os
import re
import sys

try:
    interface = os.environ["GUEST_INTERFACE"]

    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}", interface):
        raise ValueError("Invalid guest interface name")

    guest = ipaddress.IPv4Interface(os.environ["GUEST_ADDRESS"])

    if str(guest) != os.environ["GUEST_ADDRESS"]:
        raise ValueError("Guest address must use canonical IPv4 CIDR notation")
    gateway = ipaddress.IPv4Address(os.environ["GATEWAY_IP"])
    expected = ipaddress.IPv4Address(os.environ["EXPECTED_IPV4"])

    if gateway not in guest.network or gateway == guest.ip:
        raise ValueError("Invalid gateway for guest network")

    for address in (guest.ip, gateway, expected):
        if address.is_unspecified or address.is_multicast:
            raise ValueError("Invalid acceptance IPv4 address")

    for key in ("GATEWAY_NAME", "TEST_FQDN"):
        name = os.environ[key].rstrip(".")

        if len(name) > 253 or not all(
            re.fullmatch(
                r"[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?",
                label,
            )
            for label in name.split(".")
        ):
            raise ValueError("Invalid acceptance DNS name")

except (KeyError, ValueError) as error:
    sys.exit(f"[FAIL] Invalid guest profile: {error}")

print("[PASS] Guest profile validated")
PYTHON
}

run_guest_checks() {
    local report="$1"

    ACCEPTANCE_REPORT="$report" bash "$ROOT/guest.sh"
    validate_guest_report "$report"
}

run_acceptance() {
    local recovery_release_file=""

    section "Initial guest startup"

    service_owned=1
    service_control start
    wait_for_gateway

    section "Guest connectivity"

    run_guest_checks "$report_dir/guest.tap"

    section "Initial network probes"

    network_probes initial

    if ((capacity_mode == 1)); then
        section "Automated forwarding and local service capacity"

        network_probes capacity

        section "Recovery with TCP and UDP resources occupied"

        local ready_file="$report_dir/recovery-hold.ready"
        [[ ! -e "$ready_file" ]] || die "Recovery hold evidence already exists"

        recovery_release_file="$report_dir/recovery-hold.release"

        if [[ -e "$recovery_release_file" || -L "$recovery_release_file" ||
            -e "${recovery_release_file}.ack" || -L "${recovery_release_file}.ack" ]]; then
            die "Recovery hold release evidence already exists"
        fi

        start_recovery_hold "$ready_file" "$recovery_release_file"

        local ready_deadline=$((SECONDS + 30))
        while [[ ! -f "$ready_file" ]]; do
            if ! kill -0 "$hold_pid" 2>/dev/null; then
                wait_owned_hold || die "Recovery hold probes failed before readiness"
                die "Recovery hold probes exited without readiness evidence"
            fi

            if ((SECONDS >= ready_deadline)); then
                die "Recovery hold probes did not admit TCP and UDP in time"
            fi

            sleep 0.25
        done

        printf '[PASS] Same-runtime TCP and UDP recovery hold is ready\n'
        printf '[WAIT] Holding both admitted flows through one telemetry interval\n'
        sleep 12
    fi

    section "Managed transport recovery"

    authorize_service_control

    RECOVERY_MANAGED=1 \
        RECOVERY_HOLD_RELEASE_FILE="$recovery_release_file" \
        RECOVERY_TIMEOUT=120 \
        ACCEPTANCE_REPORT="$report_dir/recovery.tap" \
        bash "$ROOT/recovery.sh"

    validate_recovery_report "$report_dir/recovery.tap"

    if ((capacity_mode == 1)); then
        if ! wait_owned_hold; then
            die "Recovery hold flow did not finish after transport interruption"
        fi
    fi

    section "Recovered guest connectivity"

    run_guest_checks "$report_dir/guest-recovered.tap"

    network_probes recovered

    section "Host shutdown preparation"

    authorize_shutdown_probe

    network_probes shutdown --receipt-token "$SHUTDOWN_RECEIPT_TOKEN"
    shutdown_completion="$(read_shutdown_completion "$SHUTDOWN_RECEIPT_TOKEN")"

    section "Guest shutdown"

    authorize_service_control
    service_control stop
    guest_service_stopped || die "Guest service did not stop cleanly"
    service_owned=0
    printf '[PASS] Guest service inactive, dead and successful\n'
    shutdown_fields="${shutdown_completion#SHUTDOWN-COMPLETE }"
    shutdown_fields="${shutdown_fields#"$SHUTDOWN_RECEIPT_TOKEN "}"
    printf 'GUEST-ACCEPTED %s %s\n' "$SHUTDOWN_RECEIPT_TOKEN" "$shutdown_fields"

    printf '\nPASS: Guest acceptance sequence completed.\n'
    printf 'Evidence directory: %s\n' "$report_dir"
}

main() {
    section "Preflight"

    if (($# < 2 || $# > 3)); then
        printf 'Usage: %s PROFILE REPORT_DIRECTORY [standard|capacity]\n' "$0" >&2
        exit 2
    fi

    profile="$1"
    report_dir="$2"
    if (($# == 3)); then
        case "$3" in
            standard) capacity_mode=0 ;;
            capacity) capacity_mode=1 ;;
            *) die "Acceptance mode must be standard or capacity" ;;
        esac
    fi

    [[ -f "$profile" && -r "$profile" ]] ||
        die "Acceptance profile unavailable"

    [[ -t 0 ]] ||
        die "Interactive synchronization requires a terminal"

    for command in bash python3 ip curl host grep awk ps setsid \
        systemctl sudo timeout tee mkdir diff; do

        command -v "$command" >/dev/null ||
            die "Missing command: $command"
    done

    if [[ "$profile" != */* ]]; then
        profile="./$profile"
    fi

    # The local profile is trusted shell configuration.
    # shellcheck disable=SC1090
    source "$profile"

    : "${GUEST_INTERFACE:?Missing guest interface}"
    : "${GUEST_ADDRESS:?Missing guest address}"
    : "${GATEWAY_IP:?Missing gateway address}"
    : "${GATEWAY_NAME:?Missing gateway name}"
    : "${TEST_FQDN:?Missing host DNS test name}"
    : "${EXPECTED_IPV4:?Missing expected host DNS address}"
    : "${TCP_ALLOWED_1:?Missing first authorized TCP endpoint}"
    : "${TCP_ALLOWED_2:?Missing second authorized TCP endpoint}"
    : "${TCP_DENIED:?Missing denied TCP endpoint}"
    : "${UDP_ECHO:?Missing UDP echo endpoint}"
    : "${UDP_ALLOWED:?Missing authorized UDP endpoint}"
    : "${UDP_DENIED:?Missing denied UDP endpoint}"

    DNS_RCODE="${DNS_RCODE:-3}"

    export GUEST_INTERFACE GUEST_ADDRESS GATEWAY_IP GATEWAY_NAME
    export TEST_FQDN EXPECTED_IPV4

    unset TEST_ALLOWED_URL TEST_DENIED_URL

    for script in guest.sh recovery.sh network-probes.py; do
        [[ -r "$ROOT/$script" ]] ||
            die "Missing acceptance component: $script"
    done

    [[ ! -e "$report_dir" ]] ||
        die "Report directory already exists"

    if ! guest_service_stopped; then
        die "Guest service must be loaded, inactive and clean before acceptance"
    fi

    validate_guest_profile
    invoke_network_probes initial --validate-only

    authorize_service_control

    mkdir -m 700 -- "$report_dir"

    trap 'cleanup "$?"' EXIT
    trap 'handle_hold_signal INT' INT
    trap 'handle_hold_signal TERM' TERM

    run_acceptance
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
