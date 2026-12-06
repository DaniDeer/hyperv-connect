#!/usr/bin/env bash

set -euo pipefail

export LC_ALL=C

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"

FORWARDER="${FORWARDER:-$ROOT/gvforwarder-nix}"
TAP_INTERFACE="${TAP_INTERFACE:-tap0}"
TAP_MAC="${TAP_MAC:-5a:94:ef:e4:0c:ee}"
TAP_MTU="${TAP_MTU:-1500}"
TRANSPORT_URL="${TRANSPORT_URL:-vsock://2:1024/connect}"

GUEST_ADDRESS="${GUEST_ADDRESS:-192.168.127.2/24}"
GATEWAY_IP="${GATEWAY_IP:-192.168.127.1}"

CARRIER_TIMEOUT="${CARRIER_TIMEOUT:-30}"
DHCP_TIMEOUT="${DHCP_TIMEOUT:-30}"
SHUTDOWN_TIMEOUT="${SHUTDOWN_TIMEOUT:-10}"

FORWARDER_PID=""

fail() {
    echo "[FAIL] $*" >&2
    exit 1
}

cleanup() {
    if [[ -n "$FORWARDER_PID" ]]; then
        echo ""
        echo "Stopping guest forwarder..."

        if kill -0 "$FORWARDER_PID" 2>/dev/null; then
            kill -TERM "$FORWARDER_PID" 2>/dev/null || true

            local deadline=$((SECONDS + SHUTDOWN_TIMEOUT))

            while kill -0 "$FORWARDER_PID" 2>/dev/null; do
                if (( SECONDS >= deadline )); then
                    echo "[WARN] Forwarder shutdown timed out."
                    echo "[WARN] Forcing forwarder termination."

                    kill -KILL "$FORWARDER_PID" \
                        2>/dev/null || true

                    break
                fi

                sleep 1
            done
        fi

        wait "$FORWARDER_PID" 2>/dev/null || true
    fi

    echo "Persistent TAP interface retained."
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

has_carrier() {
    [[ "$(cat "/sys/class/net/$TAP_INTERFACE/carrier" \
        2>/dev/null || true)" == "1" ]]
}

has_address() {
    ip -4 -o addr show dev "$TAP_INTERFACE" |
        awk -v expected="$GUEST_ADDRESS" '
            $4 == expected { found = 1 }
            END { exit !found }
        '
}

has_default_route() {
    ip -4 route show default dev "$TAP_INTERFACE" |
        awk -v gateway="$GATEWAY_IP" '
            $1 == "default" &&
            $2 == "via" &&
            $3 == gateway { found = 1 }
            END { exit !found }
        '
}

forwarder_running() {
    kill -0 "$FORWARDER_PID" 2>/dev/null
}

wait_for() {
    local description="$1"
    local timeout="$2"
    shift 2

    local deadline=$((SECONDS + timeout))

    while ! "$@"; do
        forwarder_running ||
            fail "Guest forwarder terminated during startup."

        if (( SECONDS >= deadline )); then
            fail "Timeout waiting for $description."
        fi

        sleep 1
    done

    echo "[PASS] $description"
}

echo "=== Hyper-V Connect Guest Startup ==="

[[ "$EUID" -eq 0 ]] ||
    fail "Run this script with sudo."

[[ -x "$FORWARDER" ]] ||
    fail "Guest forwarder is not executable: $FORWARDER"

for command in ip dhcpcd curl awk sha256sum systemctl flock; do
    command -v "$command" >/dev/null ||
        fail "Required command not found: $command"
done

for timeout in "$CARRIER_TIMEOUT" "$DHCP_TIMEOUT" "$SHUTDOWN_TIMEOUT"; do
    [[ "$timeout" =~ ^[1-9][0-9]*$ ]] ||
        fail "Timeout must be a positive integer."
done

[[ "$TAP_INTERFACE" =~ ^[a-zA-Z0-9_-]{1,15}$ ]] ||
    fail "Invalid TAP interface name."

# Prevent concurrent startup scripts from managing the same TAP.
LOCK_PATH="/run/lock/hyperv-connect-${TAP_INTERFACE}.lock"

exec 9>"$LOCK_PATH"

flock -n 9 ||
    fail "Another startup script is managing $TAP_INTERFACE."

systemctl is-active --quiet dhcpcd.service ||
    fail "The native dhcpcd service is not active."

echo "Forwarder:  $FORWARDER"
echo "Interface:  $TAP_INTERFACE"
echo "MAC:        $TAP_MAC"
echo "MTU:        $TAP_MTU"
echo "Transport:  $TRANSPORT_URL"

sha256sum "$FORWARDER"

echo ""
echo "=== Prepare Persistent TAP ==="

if ip link show dev "$TAP_INTERFACE" >/dev/null 2>&1; then
    echo "Existing interface detected: $TAP_INTERFACE"

    if ! ip tuntap show |
        awk -v name="$TAP_INTERFACE:" '
            $1 == name && $2 == "tap" {
                for (i = 3; i <= NF; i++) {
                    if ($i == "persist") found = 1
                }
            }
            END { exit !found }
        '; then
        fail "Existing interface is not a persistent TAP."
    fi

    if has_carrier; then
        fail "TAP already has carrier. Check for an active forwarder."
    fi
else
    ip tuntap add dev "$TAP_INTERFACE" mode tap
fi

ip link set dev "$TAP_INTERFACE" \
    address "$TAP_MAC" \
    mtu "$TAP_MTU" \
    up

echo "[PASS] Persistent TAP prepared"

echo ""
echo "=== Start Guest Forwarder ==="

"$FORWARDER" \
    -iface "$TAP_INTERFACE" \
    -mtu "$TAP_MTU" \
    -persist \
    -preexisting \
    -stop-if-exist="" \
    -url "$TRANSPORT_URL" 9>&- &

FORWARDER_PID=$!

echo "Guest forwarder PID: $FORWARDER_PID"

wait_for "TAP carrier" "$CARRIER_TIMEOUT" has_carrier

echo ""
echo "=== Native DHCP Configuration ==="

# Request configuration from the existing dhcpcd daemon.
# A successful control command does not imply lease readiness.
dhcpcd -4 -d -t "$DHCP_TIMEOUT" "$TAP_INTERFACE"

wait_for "Expected IPv4 address" "$DHCP_TIMEOUT" has_address

wait_for "Expected default route" "$DHCP_TIMEOUT" has_default_route

echo ""
echo "=== Gateway Readiness ==="

response="$(
    curl \
        --noproxy '*' \
        --fail \
        --silent \
        --show-error \
        --connect-timeout 5 \
        --max-time 10 \
        "http://$GATEWAY_IP:8080"
)" || fail "Local gateway HTTP request failed."

[[ "$response" == "PASS: native TCP networking" ]] ||
    fail "Unexpected gateway response."

echo "[PASS] Local gateway HTTP service"

ip -br addr show dev "$TAP_INTERFACE"
ip -4 route show dev "$TAP_INTERFACE"

echo ""
echo "=== Guest Network Ready ==="
echo "Keep this script running."
echo "Press Ctrl+C to stop the guest forwarder."

wait "$FORWARDER_PID"
