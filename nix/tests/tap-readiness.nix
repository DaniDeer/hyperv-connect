{
  pkgs,
}:

let
  helper = pkgs.callPackage ../packages/tap-readiness.nix {
    sysfsRoot = "./fixtures";
  };

in

pkgs.runCommand "hyperv-connect-tap-readiness-tests"
  {
    nativeBuildInputs = [
      pkgs.coreutils
      pkgs.gnugrep
    ];
  }
  ''
    set -euo pipefail

    export LC_ALL=C

    helper="${helper}/bin/hyperv-connect-tap-ready"

    interface="hvtest0"
    mac="02:00:00:00:00:42"
    mtu="1500"

    device="./fixtures/$interface"

    mkdir -p "$out"

    exec > >(tee "$out/report.txt") 2>&1

    checks=0

    pass() {
      echo "PASS: $1"
      checks=$((checks + 1))
    }

    fail() {
      echo "FAIL: $1" >&2
      exit 1
    }

    reset_fixture() {
      rm -rf ./fixtures
      mkdir -p "$device"

      printf '1\n' > "$device/type"
      printf '0x1802\n' > "$device/tun_flags"
      printf '0\n' > "$device/owner"
      printf '0\n' > "$device/group"
      printf '%s\n' "$mac" > "$device/address"
      printf '%s\n' "$mtu" > "$device/mtu"
      printf '0x1003\n' > "$device/flags"
      printf '0\n' > "$device/carrier"
    }

    expect_success() {
      local description="$1"
      shift

      local output

      output="$(timeout 10s "$helper" "$@" 2>&1)" ||
        fail "$description: $output"

      grep -Fq "Persistent TAP interface $interface is ready" \
        <<< "$output" ||
        fail "$description: readiness message missing"

      pass "$description"
    }

    expect_failure() {
      local description="$1"
      local expected="$2"
      shift 2

      local status=0
      local output

      output="$(timeout 10s "$helper" "$@" 2>&1)" ||
        status=$?

      [[ "$status" -eq 1 ]] ||
        fail "$description: unexpected exit status $status"

      grep -Fq -- "$expected" <<< "$output" ||
        fail "$description: unexpected output: $output"

      pass "$description"
    }

    echo "Hyper-V Connect TAP Readiness Validation"
    echo "======================================="

    echo ""
    echo "=== Successful readiness validation ==="

    reset_fixture

    expect_success "Persistent TAP without carrier" \
      "$interface" "$mac" "$mtu" 1

    printf '1\n' > "$device/carrier"

    expect_success "Persistent TAP with carrier" \
      "$interface" "$mac" "$mtu" 1

    rm "$device/carrier"

    expect_success "Carrier attribute not required" \
      "$interface" "$mac" "$mtu" 1

    printf '02:aa:bb:cc:dd:42\n' > "$device/address"

    expect_success "Uppercase expected MAC normalized" \
      "$interface" "02:AA:BB:CC:DD:42" "$mtu" 1

    echo ""
    echo "=== Missing interface and attributes ==="

    reset_fixture
    rm -rf "$device"

    expect_failure "Missing interface" \
      "Interface not yet available" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    rm "$device/tun_flags"

    expect_failure "Missing sysfs attribute" \
      "Interface attributes not yet available" \
      "$interface" "$mac" "$mtu" 1

    echo ""
    echo "=== Invalid TAP configuration ==="

    reset_fixture
    printf '772\n' > "$device/type"

    expect_failure "Non-Ethernet interface rejected" \
      "Interface is not an Ethernet device" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '0x1801\n' > "$device/tun_flags"

    expect_failure "TUN instead of TAP rejected" \
      "Interface is not a TAP device" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '0x1002\n' > "$device/tun_flags"

    expect_failure "Non-persistent TAP rejected" \
      "TAP persistence is not enabled" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '0x1902\n' > "$device/tun_flags"

    expect_failure "Multi-queue TAP rejected" \
      "Multi-queue TAP is not supported" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '1000\n' > "$device/owner"

    expect_failure "Incorrect TAP owner rejected" \
      "Unexpected TAP owner" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '1000\n' > "$device/group"

    expect_failure "Incorrect TAP group rejected" \
      "Unexpected TAP group" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '02:00:00:00:00:99\n' > "$device/address"

    expect_failure "Incorrect MAC rejected" \
      "Unexpected MAC address" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '1400\n' > "$device/mtu"

    expect_failure "Incorrect MTU rejected" \
      "Unexpected MTU" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf '0x1002\n' > "$device/flags"

    expect_failure "Administratively down TAP rejected" \
      "Interface is not administratively UP" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf 'invalid\n' > "$device/tun_flags"

    expect_failure "Malformed TUN flags rejected" \
      "Invalid interface flags" \
      "$interface" "$mac" "$mtu" 1

    reset_fixture
    printf 'invalid\n' > "$device/flags"

    expect_failure "Malformed interface flags rejected" \
      "Invalid interface flags" \
      "$interface" "$mac" "$mtu" 1

    echo ""
    echo "=== Invalid command-line parameters ==="

    reset_fixture

    expect_failure "Missing arguments rejected" \
      "Usage:" \
      "$interface"

    expect_failure "Invalid interface name rejected" \
      "Invalid interface name" \
      "../invalid" "$mac" "$mtu" 1

    expect_failure "Overlong interface name rejected" \
      "Invalid interface name" \
      "abcdefghijklmnop" "$mac" "$mtu" 1

    expect_failure "Invalid MAC argument rejected" \
      "Invalid expected MAC address" \
      "$interface" "invalid" "$mtu" 1

    expect_failure "Malformed MTU argument rejected" \
      "Invalid expected MTU" \
      "$interface" "$mac" "invalid" 1

    expect_failure "MTU below supported range rejected" \
      "Expected MTU outside supported range" \
      "$interface" "$mac" 575 1

    expect_failure "MTU above supported range rejected" \
      "Expected MTU outside supported range" \
      "$interface" "$mac" 1501 1

    expect_failure "Zero timeout rejected" \
      "Invalid readiness timeout" \
      "$interface" "$mac" "$mtu" 0

    expect_failure "Malformed timeout rejected" \
      "Invalid readiness timeout" \
      "$interface" "$mac" "$mtu" "invalid"

    echo ""
    echo "=== Delayed readiness ==="

    reset_fixture
    printf '0x1002\n' > "$device/flags"

    (
      sleep 1
      printf '0x1003\n' > "$device/flags"
    ) &

    update_pid=$!

    expect_success "Delayed administrative readiness" \
      "$interface" "$mac" "$mtu" 5

    wait "$update_pid"

    echo ""
    echo "$checks checks passed."
    echo "TAP READINESS VALIDATION SUCCESSFUL"
  ''
