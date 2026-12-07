{
  lib,
  writeShellApplication,
  coreutils,
  sysfsRoot ? "/sys/class/net",
}:

writeShellApplication {
  name = "hyperv-connect-tap-ready";

  runtimeInputs = [
    coreutils
  ];

  text = ''
    export LC_ALL=C

    fail() {
      echo "ERROR: $*" >&2
      exit 1
    }

    if [[ "$#" -ne 4 ]]; then
      fail "Usage: hyperv-connect-tap-ready <interface> <mac> <mtu> <timeout>"
    fi

    interface="$1"
    expected_mac="$2"
    expected_mtu="$3"
    timeout="$4"

    [[ "$interface" =~ ^[a-zA-Z0-9_-]{1,15}$ ]] ||
      fail "Invalid interface name"

    [[ "$expected_mac" =~ ^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$ ]] ||
      fail "Invalid expected MAC address"

    [[ "$expected_mtu" =~ ^[1-9][0-9]{0,3}$ ]] ||
      fail "Invalid expected MTU"

    (( expected_mtu >= 576 && expected_mtu <= 1500 )) ||
      fail "Expected MTU outside supported range"

    [[ "$timeout" =~ ^[1-9][0-9]{0,3}$ ]] ||
      fail "Invalid readiness timeout"

    expected_mac="''${expected_mac,,}"

    # Fixed at package construction time.
    readonly sysfs_root=${lib.escapeShellArg sysfsRoot}

    device="$sysfs_root/$interface"

    # Linux network interface flags.
    readonly IFF_UP=0x0001

    # Linux TUN/TAP flags.
    readonly IFF_TUN=0x0001
    readonly IFF_TAP=0x0002
    readonly IFF_MULTI_QUEUE=0x0100
    readonly IFF_PERSIST=0x0800

    reason="Interface not yet available"

    check_ready() {
      local type tun_flags owner group mac mtu flags

      reason="Interface not yet available"
      [[ -d "$device" ]] || return 1

      reason="Interface attributes not yet available"

      type="$(cat "$device/type" 2>/dev/null)" || return 1
      tun_flags="$(cat "$device/tun_flags" 2>/dev/null)" || return 1
      owner="$(cat "$device/owner" 2>/dev/null)" || return 1
      group="$(cat "$device/group" 2>/dev/null)" || return 1
      mac="$(cat "$device/address" 2>/dev/null)" || return 1
      mtu="$(cat "$device/mtu" 2>/dev/null)" || return 1
      flags="$(cat "$device/flags" 2>/dev/null)" || return 1

      reason="Interface is not an Ethernet device"
      [[ "$type" == "1" ]] || return 1

      reason="Invalid interface flags"
      [[ "$tun_flags" =~ ^0x[0-9a-fA-F]{1,8}$ ]] || return 1
      [[ "$flags" =~ ^0x[0-9a-fA-F]{1,8}$ ]] || return 1

      reason="Interface is not a TAP device"
      (( (tun_flags & (IFF_TUN | IFF_TAP)) == IFF_TAP )) ||
        return 1

      reason="TAP persistence is not enabled"
      (( (tun_flags & IFF_PERSIST) != 0 )) || return 1

      reason="Multi-queue TAP is not supported"
      (( (tun_flags & IFF_MULTI_QUEUE) == 0 )) || return 1

      reason="Unexpected TAP owner: $owner"
      [[ "$owner" == "0" ]] || return 1

      reason="Unexpected TAP group: $group"
      [[ "$group" == "0" ]] || return 1

      reason="Unexpected MAC address: $mac"
      [[ "$mac" == "$expected_mac" ]] || return 1

      reason="Unexpected MTU: $mtu"
      [[ "$mtu" == "$expected_mtu" ]] || return 1

      reason="Interface is not administratively UP"
      (( (flags & IFF_UP) != 0 )) || return 1

      return 0
    }

    echo "Waiting for persistent TAP interface $interface"

    deadline=$((SECONDS + timeout))

    until check_ready; do
      if (( SECONDS >= deadline )); then
        fail "TAP readiness timeout for $interface: $reason"
      fi

      sleep 1
    done

    echo "Persistent TAP interface $interface is ready"
  '';

  meta = {
    description = "Read-only readiness validation for persistent guest TAP interfaces";
    platforms = lib.platforms.linux;
    mainProgram = "hyperv-connect-tap-ready";
  };
}
