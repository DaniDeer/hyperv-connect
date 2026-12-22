#!/usr/bin/env bash

set -uo pipefail

export LC_ALL=C

gateway="${GATEWAY_IP:-192.168.127.1}"
timeout="${RECOVERY_TIMEOUT:-60}"
managed="${RECOVERY_MANAGED:-0}"
service="hyperv-connect.service"
restore_required=0
hold_release_file="${RECOVERY_HOLD_RELEASE_FILE:-}"

service_control() {
    local limit="${2:-30}"

    timeout --kill-after=5s "${limit}s" sudo -n systemctl "$1" "$service"
}

# Invoked indirectly by the EXIT trap.
# shellcheck disable=SC2329
restore_service() {
    local status=$?

    if ((restore_required == 1)); then
        printf '[WARN] Attempting guest service restoration\n'

        if ! service_control start; then
            printf '[ERROR] Guest service restoration failed\n' >&2
            status=1
        fi
    fi

    exit "$status"
}

release_recovery_hold() {
    local release="$hold_release_file"
    local acknowledgement="${release}.ack"
    local limit=10
    local deadline

    [[ -n "$release" ]] || return 0

    if ! (
        set -o noclobber
        umask 077
        printf 'release\n' >"$release"
    ); then
        printf '[ERROR] Unable to request recovery hold release\n' >&2
        return 1
    fi

    printf '[WAIT] Waiting for recovery hold socket release\n'

    if ((timeout < limit)); then
        limit="$timeout"
    fi

    deadline=$((SECONDS + limit))

    while ((SECONDS < deadline)); do
        if [[ -f "$acknowledgement" && ! -L "$acknowledgement" ]] &&
            cmp -s -- "$acknowledgement" <(printf 'released\n'); then
            printf '[PASS] Recovery hold sockets released before transport restart\n'
            return 0
        fi

        sleep 0.05
    done

    printf '[ERROR] Recovery hold release acknowledgement timeout\n' >&2
    return 1
}

case "$managed" in
    0) ;;
    1)
        if ! command -v systemctl >/dev/null ||
            ! command -v sudo >/dev/null ||
            ! command -v timeout >/dev/null ||
            ! systemctl is-active --quiet "$service"; then
            printf '[ERROR] Managed guest service is not ready\n'
            exit 2
        fi

        if ! timeout --kill-after=5s 10s sudo -n -v; then
            printf '[ERROR] Authorized sudo session required\n'
            exit 2
        fi

        trap restore_service EXIT
        trap 'exit 130' INT
        trap 'exit 143' TERM
        ;;
    *)
        printf '[ERROR] Invalid managed recovery mode\n'
        exit 2
        ;;
esac

if [[ ! "$timeout" =~ ^[1-9][0-9]*$ ]]; then
    printf '[ERROR] Invalid recovery timeout\n'
    exit 2
fi

if [[ -n "$hold_release_file" ]]; then
    if ((managed != 1)); then
        printf '[ERROR] Recovery hold release requires managed recovery\n' >&2
        exit 2
    fi

    if ! command -v cmp >/dev/null; then
        printf '[ERROR] Missing command: cmp\n' >&2
        exit 2
    fi

    if [[ -e "$hold_release_file" || -L "$hold_release_file" ||
        -e "${hold_release_file}.ack" || -L "${hold_release_file}.ack" ]]; then
        printf '[ERROR] Recovery hold release evidence already exists\n' >&2
        exit 2
    fi
fi

if ! command -v curl >/dev/null 2>&1; then
    printf '[ERROR] Missing command: curl\n'
    exit 2
fi

report="${ACCEPTANCE_REPORT:-recovery-acceptance.tap}"

if ! (
    set -o noclobber
    printf 'TAP version 13\n1..3\n' >"$report"
); then
    printf '[ERROR] Unable to create recovery report\n'
    exit 2
fi

record_result() {
    if ! printf '%s\n' "$1" >>"$report"; then
        printf '[ERROR] Unable to write recovery report\n'
        exit 2
    fi
}

probe() {
    local response
    local limit="${1:-2}"

    if ((limit <= 0)); then
        return 1
    fi

    response="$(curl \
        --noproxy '*' \
        --fail \
        --silent \
        --connect-timeout 1 \
        --max-time "$limit" \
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

if ((managed == 1)); then
    restore_required=1

    if ! service_control stop; then
        printf '[FAIL] Unable to stop managed guest service\n'

        record_result "not ok 2 - Transport interruption"
        record_result "ok 3 - Gateway recovery # SKIP Service stop failed"

        exit 1
    fi
fi

deadline=$((SECONDS + timeout))
interrupted=0

while ((SECONDS < deadline)); do
    remaining=$((deadline - SECONDS))

    if ((remaining <= 0)); then
        break
    fi

    probe_limit=$((remaining < 2 ? remaining : 2))

    if ! probe "$probe_limit"; then
        if ((SECONDS < deadline)); then
            interrupted=1
        fi

        break
    fi

    sleep 1
done

if ((interrupted == 0)); then
    printf '[FAIL] No transport interruption observed\n'

    record_result "not ok 2 - Transport interruption"
    record_result "ok 3 - Gateway recovery # SKIP No interruption observed"

    exit 1
fi

printf '[PASS] Gateway connectivity interrupted\n'
record_result "ok 2 - Transport interruption"

if ! release_recovery_hold; then
    printf '[FAIL] Recovery hold release was not confirmed\n'
    record_result "not ok 3 - Gateway recovery"
    exit 1
fi

printf 'Waiting for gateway recovery...\n'

started=$SECONDS
deadline=$((started + timeout))

if ((managed == 1)); then
    remaining=$((deadline - SECONDS))
    start_limit=$((remaining < 30 ? remaining : 30))

    if ((start_limit <= 0)) ||
        ! service_control start "$start_limit"; then
        printf '[FAIL] Unable to start managed guest service\n'
        record_result "not ok 3 - Gateway recovery"
        exit 1
    fi

    restore_required=0
fi

while ((SECONDS < deadline)); do
    remaining=$((deadline - SECONDS))

    if ((remaining <= 0)); then
        break
    fi

    probe_limit=$((remaining < 2 ? remaining : 2))

    if probe "$probe_limit" && ((SECONDS < deadline)); then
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
