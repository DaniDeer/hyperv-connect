#!/usr/bin/env bash

set -euo pipefail

export LC_ALL=C

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
service="hyperv-connect.service"
service_owned=0

die() {
    printf '[FAIL] %s\n' "$*" >&2
    exit 1
}

section() {
    printf '\n=== %s ===\n' "$1"
}

service_control() {
    timeout --kill-after=5s 30s sudo -n systemctl "$1" "$service"
}

# Invoked indirectly by the EXIT trap.
# shellcheck disable=SC2329
cleanup() {
    local status=$?

    if ((service_owned == 1)); then
        if ! service_control stop; then
            printf '[FAIL] Guest service cleanup failed\n' >&2
            status=1
        fi
    fi

    exit "$status"
}

confirm() {
    local response

    printf '\n%s\n' "$1"
    printf 'Enter YES to continue: '

    if ! read -r -t 300 response; then
        die "Synchronization timeout or input unavailable"
    fi

    [[ "$response" == "YES" ]] ||
        die "Synchronization not confirmed"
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

    python3 -B "$ROOT/network-probes.py" "$phase" \
        --source "${GUEST_ADDRESS%/*}" \
        --tcp-allowed "$TCP_ALLOWED_1" \
        --tcp-allowed "$TCP_ALLOWED_2" \
        --tcp-denied "$TCP_DENIED" \
        --udp-echo "$UDP_ECHO" \
        --udp-allowed "$UDP_ALLOWED" \
        --udp-denied "$UDP_DENIED" \
        --dns-rcode "$DNS_RCODE" "$@"
}

network_probes() {
    local phase="$1"

    invoke_network_probes "$phase" |
        tee "$report_dir/network-${phase}.log"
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

run_guest_checks() {
    local report="$1"

    ACCEPTANCE_REPORT="$report" bash "$ROOT/guest.sh"
    validate_guest_report "$report"
}

run_acceptance() {
    section "Initial guest startup"

    service_owned=1
    service_control start
    wait_for_gateway

    section "Guest connectivity"

    run_guest_checks "$report_dir/guest.tap"

    section "Initial network probes"

    network_probes initial

    confirm "Confirm initial host flow evidence and UDP idle timeout."

    section "Managed transport recovery"

    RECOVERY_MANAGED=1 \
        RECOVERY_TIMEOUT=120 \
        ACCEPTANCE_REPORT="$report_dir/recovery.tap" \
        bash "$ROOT/recovery.sh"

    section "Recovered guest connectivity"

    run_guest_checks "$report_dir/guest-recovered.tap"

    network_probes recovered

    confirm "Confirm recovered host flow evidence and shutdown probe authorization."

    section "Host shutdown preparation"

    network_probes shutdown

    confirm "Confirm active UDP evidence and completed graceful host shutdown."

    section "Guest shutdown"

    service_control stop
    service_owned=0

    printf '\nPASS: Guest acceptance sequence completed.\n'
    printf 'Evidence directory: %s\n' "$report_dir"
}

main() {
    section "Preflight"

    if (($# != 2)); then
        printf 'Usage: %s PROFILE REPORT_DIRECTORY\n' "$0" >&2
        exit 2
    fi

    profile="$1"
    report_dir="$2"

    [[ -f "$profile" && -r "$profile" ]] ||
        die "Acceptance profile unavailable"

    [[ -t 0 ]] ||
        die "Interactive synchronization requires a terminal"

    for command in bash python3 ip curl host grep awk \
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

    if systemctl is-active --quiet "$service"; then
        die "Guest service must be inactive before acceptance"
    fi

    invoke_network_probes initial --validate-only

    timeout --kill-after=5s 120s sudo -v

    mkdir -m 700 -- "$report_dir"

    trap cleanup EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM

    run_acceptance
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
