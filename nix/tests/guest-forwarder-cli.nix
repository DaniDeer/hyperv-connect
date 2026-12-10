{
  pkgs,
  gvforwarder,
  goCompiler,
}:

pkgs.runCommand "hyperv-connect-guest-forwarder-cli"
  {
    nativeBuildInputs = [
      pkgs.coreutils
      pkgs.gnugrep
      goCompiler
    ];
  }
  ''
    set -euo pipefail

    export LC_ALL=C

    forwarder="${gvforwarder}/bin/gvforwarder"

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

    echo "Hyper-V Connect Guest Forwarder CLI Validation"
    echo "=============================================="
    echo ""

    test -x "$forwarder" ||
      fail "Forwarder executable unavailable"

    pass "Forwarder executable available"

    sha256sum "$forwarder"

    echo ""
    echo "=== Embedded Go compiler version ==="

    expected_go="go${goCompiler.version}"

    build_info="$(go version "$forwarder")" ||
      fail "Unable to inspect embedded Go version"

    printf '%s\n' "$build_info"

    actual_go="''${build_info##* }"

    [[ "$actual_go" == "$expected_go" ]] ||
      fail "Expected $expected_go, found $actual_go"

    pass "Embedded Go version matches pinned compiler: $expected_go"

    echo ""
    echo "=== Required CLI flags ==="

    help="$(timeout 5s "$forwarder" -help 2>&1)" ||
      fail "Help command failed"

    for flag in \
      iface \
      mtu \
      persist \
      preexisting \
      stop-if-exist \
      url
    do
      if ! grep -Eq -- \
        "^[[:space:]]*-$flag([[:space:]]|$)" \
        <<< "$help"
      then
        fail "Missing required CLI flag: -$flag"
      fi

      pass "Required CLI flag: -$flag"
    done

    echo ""
    echo "=== Persistent TAP parameter validation ==="

    expected="-persist requires a non-empty interface name without allocation templates"

    for iface in "" "tap%d" "tap%02d" "tap%" "%d"; do
      status=0

      output="$(timeout 5s "$forwarder" \
        -persist \
        -iface="$iface" 2>&1)" || status=$?

      printf 'Interface: "%s", exit code: %s\n' \
        "$iface" "$status"

      printf '%s\n' "$output"

      if [[ "$status" -ne 1 ]]; then
        fail "Expected exit code 1 for interface \"$iface\""
      fi

      if ! grep -Fq -- "$expected" <<< "$output"; then
        fail "Expected validation message missing"
      fi

      pass "Invalid persistent interface name rejected: \"$iface\""
    done

    echo ""
    echo "=== Persistent TAP interface length validation ==="

    expected="-persist requires an interface name of at most 15 bytes"

    for iface in \
      "abcdefghijklmnop" \
      "abcdefghijklmnopqrstuvwxyz" \
      "äbcdefghijklmno"
    do
      status=0

      output="$(timeout 5s "$forwarder" \
        -persist \
        -iface="$iface" 2>&1)" || status=$?

      printf 'Interface: "%s", exit code: %s\n' \
        "$iface" "$status"

      printf '%s\n' "$output"

      if [[ "$status" -ne 1 ]]; then
        fail "Expected exit code 1 for interface \"$iface\""
      fi

      if ! grep -Fq -- "$expected" <<< "$output"; then
        fail "Expected length validation message missing"
      fi

      pass "Overlong persistent interface name rejected: \"$iface\""
    done

    echo ""
    echo "=== Valid interface name boundaries ==="

    for iface in "abcdefghijklmno" "äbcdefghijklmn"; do
      output="$(timeout 5s "$forwarder" \
        -persist \
        -iface="$iface" \
        -stop-if-exist=lo 2>&1)" ||
        fail "Valid boundary interface name rejected: \"$iface\""

      grep -Fq -- \
        "interface lo prevented this program to run" \
        <<< "$output" ||
        fail "Expected controlled startup exit"

      pass "15-byte persistent interface name accepted: \"$iface\""
    done

    echo ""
    echo "=== Non-persistent compatibility ==="

    output="$(timeout 5s "$forwarder" \
      -persist=false \
      -iface="abcdefghijklmnop" \
      -stop-if-exist=lo 2>&1)" ||
      fail "Non-persistent compatibility check failed"

    grep -Fq -- \
      "interface lo prevented this program to run" \
      <<< "$output" ||
      fail "Expected controlled startup exit"

    pass "Overlong name not rejected without persistence"

    echo ""
    echo "=== Version compatibility ==="

    version="$(timeout 5s "$forwarder" -version 2>&1)" ||
      fail "Version command failed"

    grep -Eq '^gvforwarder version .+' <<< "$version" ||
      fail "Unexpected version output"

    pass "Regular version command"

    for iface in "" "tap%d" "abcdefghijklmnop"; do
      output="$(timeout 5s "$forwarder" \
        -persist \
        -iface="$iface" \
        -version 2>&1)" ||
        fail "Version command failed with interface \"$iface\""

      [[ "$output" == "$version" ]] ||
        fail "Version output changed"

      pass "Version handling with interface \"$iface\""
    done

    echo ""
    echo "$checks checks passed."
    echo "GUEST FORWARDER CLI VALIDATION SUCCESSFUL"
  ''
