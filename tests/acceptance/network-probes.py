#!/usr/bin/env python3
"""Native network probes for controlled Hyper-V acceptance."""

import argparse
import errno
import ipaddress
import secrets
import socket
import struct
import sys
import select


TIMEOUT = 5
DNS_NAME = b"\x07example\x07invalid\x00"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def endpoint(value):
    address, separator, port = value.rpartition(":")

    try:
        if not separator:
            raise ValueError()

        address = str(ipaddress.IPv4Address(address))
        port = int(port)

        if not 1 <= port <= 65535:
            raise ValueError()

        return address, port

    except ValueError:
        raise argparse.ArgumentTypeError(
            "Expected an IPv4 endpoint in ADDRESS:PORT format"
        ) from None


def tcp_probe(target, source, denied=False):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.settimeout(TIMEOUT)
        sock.bind((source, 0))

        result = sock.connect_ex(target)

        expected = errno.ECONNREFUSED if denied else 0

        require(result == expected, "Unexpected TCP connection result")

    print("[PASS] TCP policy rejection" if denied else
          "[PASS] Authorized TCP connection")


def udp_echo(target, source):
    payload = secrets.token_bytes(32)

    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.settimeout(TIMEOUT)
        sock.bind((source, 0))
        sock.connect(target)
        sock.sendall(payload)

        require(
            sock.recv(4096) == payload,
            "Unexpected UDP echo response",
        )

    print("[PASS] Local UDP echo")


def dns_query(transaction_id):
    return (
        struct.pack("!HHHHHH", transaction_id, 0x0100, 1, 0, 0, 0)
        + DNS_NAME
        + struct.pack("!HH", 1, 1)
    )


def validate_dns_response(response, transaction_id, expected_rcode):
    require(len(response) >= 12, "Incomplete DNS response")

    response_id, flags = struct.unpack("!HH", response[:4])

    require(
        response_id == transaction_id,
        "DNS transaction ID mismatch",
    )

    require(flags & 0x8000, "Expected DNS response")
    require(not flags & 0x0200, "Truncated DNS response")

    require(
        flags & 0x000F == expected_rcode,
        "Unexpected DNS response code",
    )


def confirm_idle_timeout():
    print(
        "Confirm initial host flow evidence and UDP idle timeout.",
        flush=True,
    )
    print("Enter YES to continue: ", end="", flush=True)

    ready, _, _ = select.select([sys.stdin], [], [], 300)

    require(ready, "UDP idle synchronization timeout")
    require(
        sys.stdin.readline().rstrip("\\r\\n") == "YES",
        "UDP idle synchronization not confirmed",
    )


def udp_dns_probe(
    target, source, count, expected_rcode, after_transfer=None,
):
    sent_bytes = 0
    received_bytes = 0

    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.settimeout(TIMEOUT)
        sock.bind((source, 0))
        sock.connect(target)

        for _ in range(count):
            transaction_id = secrets.randbits(16)
            query = dns_query(transaction_id)

            sent_bytes += sock.send(query)

            response = sock.recv(4096)

            validate_dns_response(
                response,
                transaction_id,
                expected_rcode,
            )

            received_bytes += len(response)

        if after_transfer is not None:
            print("[PASS] Initial UDP transfers completed", flush=True)

            after_transfer()

            transaction_id = secrets.randbits(16)
            query = dns_query(transaction_id)

            sent_bytes += sock.send(query)
            response = sock.recv(4096)

            validate_dns_response(
                response,
                transaction_id,
                expected_rcode,
            )

            received_bytes += len(response)
            count += 1

            print("[PASS] UDP transfer after idle timeout on same socket")

    print("[PASS] Authorized UDP DNS transfer")
    print(f"Sent datagrams: {count}")
    print(f"Received datagrams: {count}")
    print(f"Sent bytes: {sent_bytes}")
    print(f"Received bytes: {received_bytes}")


def udp_denied_probe(target, source):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.settimeout(TIMEOUT)
        sock.bind((source, 0))
        sock.connect(target)

        try:
            sock.send(dns_query(secrets.randbits(16)))
            sock.recv(4096)
        except ConnectionRefusedError:
            print("[PASS] UDP policy rejection")
            return

    raise RuntimeError("Unexpected response from denied UDP endpoint")


def parse_args():
    parser = argparse.ArgumentParser(description=__doc__)

    parser.add_argument(
        "phase",
        choices=("initial", "recovered", "shutdown"),
    )
    parser.add_argument(
        "--source",
        required=True,
        type=ipaddress.IPv4Address,
    )
    parser.add_argument(
        "--tcp-allowed",
        action="append",
        type=endpoint,
        default=[],
    )
    parser.add_argument("--tcp-denied", type=endpoint)
    parser.add_argument("--udp-echo", type=endpoint)
    parser.add_argument("--udp-allowed", required=True, type=endpoint)
    parser.add_argument("--udp-denied", type=endpoint)
    parser.add_argument("--dns-rcode", type=int, choices=range(16), default=3)

    parser.add_argument(
        "--validate-only",
        action="store_true",
        help="Validate probe configuration without network operations",
    )
    args = parser.parse_args()

    if args.phase in ("initial", "recovered"):
        if len(set(args.tcp_allowed)) < 2:
            parser.error("Two distinct authorized TCP endpoints are required")

    if args.phase == "initial":
        if not all((args.tcp_denied, args.udp_echo, args.udp_denied)):
            parser.error("Initial phase requires echo and denied endpoints")

        if args.tcp_denied in args.tcp_allowed:
            parser.error("TCP allowed and denied endpoints must differ")

        if args.udp_denied == args.udp_allowed:
            parser.error("UDP allowed and denied endpoints must differ")

    return args


def main():
    args = parse_args()

    if args.validate_only:
        print("PASS: Network probe configuration validated.")
        return
    source = str(args.source)

    print(f"=== Native network probes: {args.phase} ===")

    if args.phase == "initial":
        udp_echo(args.udp_echo, source)

    if args.phase in ("initial", "recovered"):
        for target in args.tcp_allowed:
            tcp_probe(target, source)

    if args.phase == "initial":
        tcp_probe(args.tcp_denied, source, denied=True)

    if args.phase == "initial":
        udp_denied_probe(args.udp_denied, source)

    udp_dns_probe(
        args.udp_allowed,
        source,
        count=3 if args.phase == "initial" else 1,
        expected_rcode=args.dns_rcode,
        after_transfer=(
            confirm_idle_timeout if args.phase == "initial" else None
        ),
    )

    print(f"PASS: {args.phase} network probes completed.")


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError) as error:
        print(f"[FAIL] {error}", file=sys.stderr)
        sys.exit(1)
