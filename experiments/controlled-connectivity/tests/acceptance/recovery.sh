#!/usr/bin/env bash

set -uo pipefail

export LC_ALL=C

gateway="${GATEWAY_IP:-192.168.127.1}"
timeout="${RECOVERY_TIMEOUT:-60}"

if [[ ! "$timeout" =~ ^[1-9][0-9]*$ ]]; then
    printf '[ERROR] Invalid recovery timeout\n'
    exit 2
fi

if ! command -v curl >/dev/null 2>&1; then
    printf '[ERROR] Missing command: curl\n'
    exit 2
fi

report="${ACCEPTANCE_REPORT:-recovery-acceptance.tap}"

if ! printf 'TAP version 13\n1..3\n' > "$report"; then
    printf '[ERROR] Unable to create recovery report\n'
    exit 2
fi

record_result() {
    if ! printf '%s\n' "$1" >> "$report"; then
        printf '[ERROR] Unable to write recovery report\n'
        exit 2
    fi
}

probe() {
    local response

    response="$(curl \
        --noproxy '*' \
        --fail \
        --silent \
        --connect-timeout 1 \
        --max-time 2 \
        "http://${gateway}:8080/" 2>/dev/null)" &&
        [[ "$response" == "PASS: native TCP networking" ]]
}

printf '=== Transport Recovery ===\n'

if ! probe; then
    printf '[FAIL] Initial gateway connectivity\n'

    record_result "not ok 1 - Initial gateway connectivity"
    record_result "ok 2 - Transport interruption # SKIP Initial connectivity failed"
    record_result "ok 3 - Gateway recovery # SKIP Initial connectivity failed"

    exit 1
fi

printf '[PASS] Initial gateway connectivity\n'
record_result "ok 1 - Initial gateway connectivity"

printf 'Waiting for transport interruption...\n'

deadline=$((SECONDS + timeout))
interrupted=0

while (( SECONDS < deadline )); do
    if ! probe; then
        interrupted=1
        break
    fi

    sleep 1
done

if (( interrupted == 0 )); then
    printf '[FAIL] No transport interruption observed\n'

    record_result "not ok 2 - Transport interruption"
    record_result "ok 3 - Gateway recovery # SKIP No interruption observed"

    exit 1
fi

printf '[PASS] Gateway connectivity interrupted\n'
record_result "ok 2 - Transport interruption"

printf 'Waiting for gateway recovery...\n'

started=$SECONDS
deadline=$((SECONDS + timeout))

while (( SECONDS < deadline )); do
    if probe; then
        elapsed=$((SECONDS - started))

        printf '[PASS] Gateway connectivity restored\n'
        printf 'Recovery observation: %d seconds\n' "$elapsed"

        record_result "ok 3 - Gateway recovery"
        record_result "# Recovery observation: ${elapsed} seconds"

        printf 'Report: %s\n' "$report"

        exit 0
    fi

    sleep 1
done

printf '[FAIL] Gateway recovery timeout\n'
record_result "not ok 3 - Gateway recovery"

exit 1
