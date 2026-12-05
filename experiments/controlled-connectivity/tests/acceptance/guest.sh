#!/usr/bin/env bash

set -uo pipefail

export LC_ALL=C

interface="${GUEST_INTERFACE:-tap0}"
gateway="${GATEWAY_IP:-192.168.127.1}"
guest_address="${GUEST_ADDRESS:-192.168.127.2/24}"
gateway_name="${GATEWAY_NAME:-gateway.hyperv-connect.test}"

passed=0
failed=0
skipped=0

report="${ACCEPTANCE_REPORT:-guest-acceptance.tap}"
test_number=0

if ! printf 'TAP version 13\n' > "$report"; then
    printf '[ERROR] Unable to create acceptance report\n'
    exit 2
fi

record_result() {
    local status="$1"
    local description="$2"

    test_number=$((test_number + 1))

    if ! printf '%s %d - %s\n' \
        "$status" \
        "$test_number" \
        "$description" >> "$report"; then

        printf '[ERROR] Unable to write acceptance report\n'
        exit 2
    fi
}

pass() {
    printf '[PASS] %s\n' "$1"
    passed=$((passed + 1))
    record_result "ok" "$1"
}

fail() {
    printf '[FAIL] %s\n' "$1"
    failed=$((failed + 1))
    record_result "not ok" "$1"
}

skip() {
    printf '[SKIP] %s\n' "$1"
    skipped=$((skipped + 1))
    record_result "ok" "$1 # SKIP"
}

section() {
    printf '\n=== %s ===\n' "$1"
}

section "Environment"

printf 'Timestamp: %s\n' "$(date -u +%FT%TZ)"
printf 'Kernel: %s\n' "$(uname -r)"
printf 'Architecture: %s\n' "$(uname -m)"

if [[ -r /etc/os-release ]]; then
    cat /etc/os-release
fi

for command in ip curl host grep awk; do
    if ! command -v "$command" >/dev/null 2>&1; then
        printf '[ERROR] Missing command: %s\n' "$command"
        exit 2
    fi
done

section "Guest Network"

if ip link show dev "$interface" >/dev/null 2>&1; then
    pass "Guest interface exists"
else
    fail "Guest interface does not exist"
fi

addresses="$(ip -4 -o addr show dev "$interface" 2>/dev/null)"

if awk '{print $4}' <<< "$addresses" |
    grep -Fxq "$guest_address"; then
    pass "Expected guest IPv4 address"
else
    fail "Expected guest IPv4 address"
fi

routes="$(ip -4 route show dev "$interface" 2>/dev/null)"

if awk -v gateway="$gateway" \
    '$1 == "default" && $2 == "via" && $3 == gateway {
        found = 1
    }
    END { exit !found }' <<< "$routes"; then
    pass "Default route through gateway"
else
    fail "Default route through gateway"
fi

section "Local Gateway Services"

if response="$(curl \
    --noproxy '*' \
    --fail \
    --silent \
    --show-error \
    --connect-timeout 5 \
    --max-time 10 \
    "http://${gateway}:8080/")" &&
    [[ "$response" == "PASS: native TCP networking" ]]; then
    pass "Local HTTP service"
else
    fail "Local HTTP service"
fi

check_dns() {
    local description="$1"
    local expected="$2"

    shift 2

    local response

    if response="$(host -W 5 -R 1 "$@" 2>&1)" &&
        awk -v expected="$expected" \
          'NF >= 4 &&
          $(NF-2) == "has" &&
          $(NF-1) == "address" &&
          $NF == expected {
              found = 1
          }
          END { exit !found }' <<< "$response"; then
        pass "$description"
    else
        fail "$description"
        printf '%s\n' "$response"
    fi
}

check_dns \
    "Local DNS over UDP" \
    "$gateway" \
    -t A "$gateway_name" "$gateway"

check_dns \
    "Local DNS over TCP" \
    "$gateway" \
    -T -t A "$gateway_name" "$gateway"

check_dns \
    "Default system resolver" \
    "$gateway" \
    -t A "$gateway_name"

section "Native Host DNS"

if [[ -n "${TEST_FQDN:-}" &&
      -n "${EXPECTED_IPV4:-}" ]]; then

    check_dns \
        "Host DNS over UDP" \
        "$EXPECTED_IPV4" \
        -t A "$TEST_FQDN" "$gateway"

    check_dns \
        "Host DNS over TCP" \
        "$EXPECTED_IPV4" \
        -T -t A "$TEST_FQDN" "$gateway"

    check_dns \
        "Host DNS through system resolver" \
        "$EXPECTED_IPV4" \
        -t A "$TEST_FQDN"
else
    skip "External DNS: no test endpoint configured"
fi

section "External TCP Connectivity"

check_http() {
    local description="$1"
    local url="$2"
    local expected_status="$3"
    local status

    if status="$(curl \
        --noproxy '*' \
        --silent \
        --show-error \
        --connect-timeout 5 \
        --max-time 15 \
        --output /dev/null \
        --write-out '%{http_code}' \
        "$url")"; then

        if [[ "$status" == "$expected_status" ]]; then
            pass "$description (HTTP $status)"
        else
            fail "$description: expected HTTP $expected_status, got $status"
        fi
    else
        fail "$description: connection failed"
    fi
}

check_denied_tcp() {
    local description="$1"
    local url="$2"
    local result
    local exit_code=0

    result="$(curl \
        --noproxy '*' \
        --silent \
        --show-error \
        --connect-timeout 5 \
        --max-time 10 \
        --output /dev/null \
        "$url" 2>&1)" || exit_code=$?

    if [[ "$exit_code" -eq 7 ]]; then
        pass "$description (TCP connection failed as expected)"
    else
        fail "$description: unexpected result"
        printf 'curl exit code: %d\n' "$exit_code"
        printf '%s\n' "$result"
    fi
}

if [[ -n "${TEST_ALLOWED_URL:-}" ]]; then
    check_http \
        "Authorized external HTTP connection" \
        "$TEST_ALLOWED_URL" \
        "${EXPECTED_HTTP_STATUS:-200}"
else
    skip "External TCP: no authorized endpoint configured"
fi

section "Network Policy Enforcement"

if [[ -n "${TEST_DENIED_URL:-}" ]]; then
    check_denied_tcp \
        "Unauthorized TCP connection" \
        "$TEST_DENIED_URL"
else
    skip "Negative TCP policy: no test endpoint configured"
fi

section "Summary"

printf 'Passed:  %d\n' "$passed"
printf 'Failed:  %d\n' "$failed"
printf 'Skipped: %d\n' "$skipped"

if ! printf '1..%d\n' "$test_number" >> "$report"; then
    printf '[ERROR] Unable to finalize acceptance report\n'
    exit 2
fi

printf 'Report:  %s\n' "$report"

if (( failed > 0 )); then
    exit 1
fi

exit 0
