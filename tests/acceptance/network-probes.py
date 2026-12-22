#!/usr/bin/env python3
"""Native network probes for controlled Hyper-V acceptance."""

import argparse
import errno
import http.client
import ipaddress
import os
import re
import secrets
import socket
import struct
import sys
import select
import time


TIMEOUT = 5
UDP_IDLE_TIMEOUT = 60
UDP_IDLE_GRACE = 5
CAPACITY_SNAPSHOT_GRACE = 12
HELD_FLOW_TIMEOUT = 600
TCP_ADMISSION_RELEASE_TIMEOUT = 10
TCP_ADMISSION_MAX_ATTEMPTS = 8
TCP_ADMISSION_RETRY_INITIAL = 0.1
TCP_ADMISSION_RETRY_MAX = 0.5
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


def open_authorized_tcp(target, source, wait_for_release=False):
    attempts = TCP_ADMISSION_MAX_ATTEMPTS if wait_for_release else 1
    deadline = (
        time.monotonic() + TCP_ADMISSION_RELEASE_TIMEOUT
        if wait_for_release else None
    )
    retry_delay = TCP_ADMISSION_RETRY_INITIAL
    reported_wait = False

    for attempt in range(attempts):
        sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)

        try:
            remaining = (
                max(0.0, deadline - time.monotonic())
                if deadline is not None else TIMEOUT
            )
            if remaining <= 0:
                raise RuntimeError(
                    "Timed out waiting for the authorized TCP session slot"
                )

            sock.settimeout(min(TIMEOUT, remaining))
            sock.bind((source, 0))
            result = sock.connect_ex(target)

            if result == 0:
                return sock

            if not wait_for_release or result != errno.ECONNREFUSED:
                raise RuntimeError("Unexpected TCP connection result")

        except BaseException:
            sock.close()
            raise

        sock.close()

        remaining = deadline - time.monotonic()
        if attempt + 1 >= attempts or remaining <= 0:
            raise RuntimeError(
                "Timed out waiting for the authorized TCP session slot"
            )

        if not reported_wait:
            print(
                "[WAIT] Authorized TCP connection was refused; "
                "waiting briefly for the prior session to release",
                flush=True,
            )
            reported_wait = True

        time.sleep(min(retry_delay, remaining))
        retry_delay = min(retry_delay * 2, TCP_ADMISSION_RETRY_MAX)

    raise RuntimeError("Timed out waiting for the authorized TCP session slot")


def tcp_probe(target, source, denied=False, wait_for_release=False):
    if denied:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            sock.settimeout(TIMEOUT)
            sock.bind((source, 0))
            result = sock.connect_ex(target)
            require(
                result == errno.ECONNREFUSED,
                "Unexpected TCP connection result",
            )

        print("[PASS] TCP policy rejection")
        return

    sock = open_authorized_tcp(
        target,
        source,
        wait_for_release=wait_for_release,
    )
    sock.close()
    print("[PASS] Authorized TCP connection")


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


def encode_dns_name(name):
    labels = name.rstrip(".").split(".")
    require(labels and all(labels), "Invalid DNS test name")
    return b"".join(bytes([len(label)]) + label.lower().encode("ascii") for label in labels) + b"\x00"


def dns_query(transaction_id, qname=DNS_NAME):
    return (
        struct.pack("!HHHHHH", transaction_id, 0x0100, 1, 0, 0, 0)
        + qname
        + struct.pack("!HH", 1, 1)
    )


def udp_dns_exchange(sock, expected_rcode):
    transaction_id = secrets.randbits(16)
    query = dns_query(transaction_id)
    sent = sock.send(query)
    response = sock.recv(4096)
    validate_dns_response(response, transaction_id, expected_rcode)
    return sent, len(response)


def run_external_capacity_probes(args, source):
    # Drain any UDP flow left by the preceding initial-recovery probe before
    # establishing the capacity baseline. Host evidence must show that the
    # capacity probe itself occupied the configured slot.
    wait_for_udp_idle_timeout()

    tcp = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        tcp.settimeout(TIMEOUT)
        tcp.bind((source, 0))
        tcp.connect(args.tcp_allowed[0])
        print("[PASS] First TCP capacity session admitted", flush=True)

        udp.settimeout(TIMEOUT)
        udp.bind((source, 0))
        udp.connect(args.udp_allowed)
        udp_dns_exchange(udp, args.dns_rcode)
        print("[PASS] First UDP capacity flow admitted", flush=True)

        try:
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as extra:
                extra.settimeout(2)
                extra.bind((source, 0))
                extra.connect(args.tcp_allowed[1])
        except OSError as error:
            print(
                f"[OBSERVED] Additional TCP attempt did not establish ({error.__class__.__name__}); "
                "host capacity evidence is required",
                flush=True,
            )
        else:
            raise RuntimeError("Unexpected additional TCP session admission")

        try:
            with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as extra:
                extra.settimeout(2)
                extra.bind((source, 0))
                extra.connect(args.udp_allowed)
                udp_dns_exchange(extra, args.dns_rcode)
        except (socket.timeout, OSError) as error:
            print(
                f"[OBSERVED] Additional UDP attempt had no response ({error.__class__.__name__}); "
                "host capacity evidence is required",
                flush=True,
            )
        else:
            raise RuntimeError("Unexpected additional UDP flow admission")

        udp_dns_exchange(udp, args.dns_rcode)
        print("[PASS] Admitted UDP flow remained usable", flush=True)
        readable, _, _ = select.select([tcp], [], [], 0)
        if readable:
            try:
                require(
                    tcp.recv(1, socket.MSG_PEEK) != b"",
                    "Admitted TCP session closed before its capacity slot was released",
                )
            except OSError as error:
                raise RuntimeError(
                    "Unable to verify admitted TCP session remained open"
                ) from error
        print(
            f"[WAIT] Holding simultaneous TCP and UDP flows for {CAPACITY_SNAPSHOT_GRACE}s",
            flush=True,
        )
        time.sleep(CAPACITY_SNAPSHOT_GRACE)
    finally:
        tcp.close()
        udp.close()

    tcp_probe(args.tcp_allowed[1], source, wait_for_release=True)
    print("[PASS] TCP capacity released and readmitted", flush=True)
    wait_for_udp_idle_timeout()

    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as readmitted:
        readmitted.settimeout(TIMEOUT)
        readmitted.bind((source, 0))
        readmitted.connect(args.udp_allowed)
        udp_dns_exchange(readmitted, args.dns_rcode)

    print("[PASS] UDP flow readmitted after idle expiration", flush=True)
    # Closing the guest socket does not release the host-side flow immediately.
    # Let that slot expire before the subsequent recovery hold tries to occupy it.
    wait_for_udp_idle_timeout()


def read_exact(sock, size):
    data = bytearray()

    while len(data) < size:
        part = sock.recv(size - len(data))
        require(part, "Connection closed while reading a local service response")
        data.extend(part)

    return bytes(data)


def dns_tcp_exchange(
    sock,
    expected_rcode,
    name="example.invalid",
    expected_address=None,
):
    transaction_id = secrets.randbits(16)
    query = dns_query(transaction_id, encode_dns_name(name))
    sock.sendall(struct.pack("!H", len(query)) + query)
    response_size = struct.unpack("!H", read_exact(sock, 2))[0]
    validate_dns_response(
        read_exact(sock, response_size),
        transaction_id,
        expected_rcode,
        expected_name=tuple(label.lower().encode("ascii") for label in name.rstrip(".").split(".")),
        expected_address=expected_address,
    )


def wait_for_service_capacity_release(
    second,
    first,
    send_request,
    read_response,
    label,
    verify_first=None,
):
    second.settimeout(2)
    token = send_request(second)

    ready, _, _ = select.select([second], [], [], 1)
    require(not ready, f"Second {label} request was not held at capacity")

    if verify_first is not None:
        verify_first(first)

    first.close()
    second.settimeout(TIMEOUT)
    read_response(second, token)
    print(f"[PASS] Waiting {label} request admitted after capacity release", flush=True)


def local_http_capacity_probe(gateway, port=8080):
    target = (gateway, port)
    request = (
        b"GET / HTTP/1.1\r\nHost: gateway.hyperv-connect.test\r\n"
        b"Connection: keep-alive\r\n\r\n"
    )

    def send(conn):
        conn.sendall(request)
        return None

    def read(conn, _token=None):
        response = http.client.HTTPResponse(conn)
        response.begin()
        body = response.read()
        require(response.status == 200, "Unexpected local HTTP response status")
        require(body == b"PASS: native TCP networking\n", "Unexpected local HTTP response body")

    with socket.create_connection(target, timeout=TIMEOUT) as first:
        first.settimeout(TIMEOUT)
        send(first)
        read(first)

        with socket.create_connection(target, timeout=TIMEOUT) as second:
            wait_for_service_capacity_release(second, first, send, read, "HTTP")

    print("[PASS] Local HTTP connection capacity", flush=True)


def local_dns_tcp_capacity_probe(
    gateway,
    name,
    expected_address,
    port=53,
):
    target = (gateway, port)

    with socket.create_connection(target, timeout=TIMEOUT) as first:
        first.settimeout(TIMEOUT)
        dns_tcp_exchange(first, 0, name, expected_address)

        def send(conn):
            transaction_id = secrets.randbits(16)
            query = dns_query(transaction_id, encode_dns_name(name))
            conn.sendall(struct.pack("!H", len(query)) + query)
            return transaction_id

        def read(conn, transaction_id):
            size = struct.unpack("!H", read_exact(conn, 2))[0]
            validate_dns_response(
                read_exact(conn, size),
                transaction_id,
                0,
                expected_name=tuple(
                    label.lower().encode("ascii")
                    for label in name.rstrip(".").split(".")
                ),
                expected_address=expected_address,
            )

        def verify_first(conn):
            dns_tcp_exchange(conn, 0, name, expected_address)

        with socket.create_connection(target, timeout=TIMEOUT) as second:
            wait_for_service_capacity_release(
                second,
                first,
                send,
                read,
                "DNS TCP",
                verify_first=verify_first,
            )

    print("[PASS] Local DNS TCP connection capacity", flush=True)


def local_dns_udp_probe(gateway, source, name, expected_address, port=53):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.settimeout(TIMEOUT)
        sock.bind((source, 0))
        sock.connect((gateway, port))
        transaction_id = secrets.randbits(16)
        query = dns_query(transaction_id, encode_dns_name(name))
        sock.sendall(query)
        validate_dns_response(
            sock.recv(4096),
            transaction_id,
            0,
            expected_name=tuple(
                label.lower().encode("ascii")
                for label in name.rstrip(".").split(".")
            ),
            expected_address=expected_address,
        )

    print("[PASS] Local DNS UDP connectivity", flush=True)


def read_dns_name(message, offset):
    labels = []
    visited = set()
    end = None
    wire_length = 1

    while True:
        require(offset < len(message), "Incomplete DNS name")
        require(offset not in visited, "Cyclic DNS compression")
        visited.add(offset)

        size = message[offset]

        if size & 0xC0 == 0xC0:
            require(
                offset + 1 < len(message),
                "Incomplete DNS compression pointer",
            )

            pointer = (
                ((size & 0x3F) << 8) | message[offset + 1]
            )

            require(
                12 <= pointer < offset,
                "Invalid DNS compression pointer",
            )

            if end is None:
                end = offset + 2

            offset = pointer
            continue

        require(size <= 63, "Invalid DNS label length")
        offset += 1

        if size == 0:
            return tuple(labels), offset if end is None else end

        require(
            offset + size <= len(message),
            "Incomplete DNS label",
        )

        wire_length += size + 1
        require(wire_length <= 255, "DNS name too long")

        labels.append(message[offset:offset + size].lower())
        offset += size


def validate_dns_response(
    response,
    transaction_id,
    expected_rcode,
    expected_name=(b"example", b"invalid"),
    expected_address=None,
):
    require(len(response) >= 12, "Incomplete DNS response")

    (
        response_id,
        flags,
        questions,
        answers,
        authorities,
        additional,
    ) = struct.unpack("!HHHHHH", response[:12])

    require(
        response_id == transaction_id,
        "DNS transaction ID mismatch",
    )

    require(flags & 0x8000, "Expected DNS response")
    require(not flags & 0x0200, "Truncated DNS response")
    require(not flags & 0x7800, "Unexpected DNS opcode")

    require(
        flags & 0x000F == expected_rcode,
        "Unexpected DNS response code",
    )

    require(questions == 1, "Unexpected DNS question count")

    name, offset = read_dns_name(response, 12)

    require(
        name == expected_name,
        "Unexpected DNS question name",
    )

    require(offset + 4 <= len(response), "Incomplete DNS question")

    question_type, question_class = struct.unpack_from(
        "!HH", response, offset,
    )

    require(
        (question_type, question_class) == (1, 1),
        "Unexpected DNS question type or class",
    )

    offset += 4

    addresses = []

    for record_index in range(answers + authorities + additional):
        _, offset = read_dns_name(response, offset)

        require(
            offset + 10 <= len(response),
            "Incomplete DNS resource record",
        )

        record_type, record_class, _, data_length = struct.unpack_from(
            "!HHIH", response, offset,
        )

        offset += 10

        require(
            offset + data_length <= len(response),
            "Incomplete DNS resource data",
        )

        data = response[offset:offset + data_length]
        if record_index < answers and record_type == 1 and record_class == 1 and data_length == 4:
            addresses.append(ipaddress.IPv4Address(data))

        offset += data_length

    require(offset == len(response), "Unexpected trailing DNS data")
    if expected_address is not None:
        require(
            ipaddress.IPv4Address(expected_address) in addresses,
            "Local DNS response did not contain the expected IPv4 address",
        )


def wait_for_udp_idle_timeout():
    delay = UDP_IDLE_TIMEOUT + UDP_IDLE_GRACE
    print(
        f"[WAIT] Allowing the configured {UDP_IDLE_TIMEOUT}s UDP idle timeout plus "
        f"{UDP_IDLE_GRACE}s observation grace",
        flush=True,
    )
    time.sleep(delay)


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

    return count, count, sent_bytes, received_bytes


def hold_tcp_udp_flows(
    tcp_target,
    udp_target,
    source,
    expected_rcode,
    keepalive_interval=15,
    ready_file=None,
    stop_on_tcp_close=False,
    receipt_token=None,
    release_file=None,
):
    if release_file is not None:
        require(
            stop_on_tcp_close and ready_file is not None
            and receipt_token is None,
            "Explicit release requires a coordinated recovery hold",
        )
        require(
            not os.path.lexists(release_file)
            and not os.path.lexists(release_file + ".ack"),
            "Recovery hold release evidence already exists",
        )

    def release_requested():
        if release_file is None or not os.path.lexists(release_file):
            return False

        require(
            os.path.isfile(release_file)
            and not os.path.islink(release_file),
            "Invalid recovery hold release marker",
        )
        return True

    tcp = None
    udp = None
    sent = 0
    received = 0
    sent_bytes = 0
    received_bytes = 0

    try:
        tcp = open_authorized_tcp(
            tcp_target,
            source,
            wait_for_release=False,
        )
        tcp.setblocking(False)

        udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        udp.settimeout(TIMEOUT)
        udp.bind((source, 0))
        udp.connect(udp_target)
        sent_bytes, received_bytes = udp_dns_exchange(udp, expected_rcode)
        sent = received = 1

        if receipt_token is not None:
            print(
                "SHUTDOWN-READY",
                receipt_token,
                sent,
                received,
                sent_bytes,
                received_bytes,
                flush=True,
            )

        if ready_file is not None:
            flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
            descriptor = os.open(ready_file, flags, 0o600)
            with os.fdopen(descriptor, "w", encoding="ascii") as marker:
                marker.write("tcp-and-udp-admitted\n")

        print("[READY] Simultaneous TCP and UDP flows are admitted", flush=True)
        next_keepalive = time.monotonic() + keepalive_interval
        deadline = time.monotonic() + HELD_FLOW_TIMEOUT
        tcp_closed = False
        udp_failed = False

        while True:
            require(
                time.monotonic() < deadline,
                "Timed out waiting for held TCP and UDP flows to close",
            )

            if release_requested():
                break

            now = time.monotonic()
            poll_timeout = (
                1.0
                if udp_failed or (release_file is not None and tcp_closed)
                else min(1.0, max(0.0, next_keepalive - now))
            )
            ready, _, _ = select.select(
                [tcp] if not tcp_closed else [],
                [],
                [],
                poll_timeout,
            )

            if ready:
                try:
                    # The held connection carries no application data. Consume a
                    # bounded chunk so queued data cannot hide a later FIN forever.
                    tcp_closed = tcp.recv(65536) == b""
                except BlockingIOError:
                    pass
                except OSError:
                    tcp_closed = True

            if release_requested():
                break

            if (
                not udp_failed
                and not (release_file is not None and tcp_closed)
                and time.monotonic() >= next_keepalive
            ):
                try:
                    sent_count, received_count = udp_dns_exchange(
                        udp,
                        expected_rcode,
                    )
                    sent += 1
                    received += 1
                    sent_bytes += sent_count
                    received_bytes += received_count
                except OSError:
                    udp_failed = True

                next_keepalive = time.monotonic() + keepalive_interval

            if release_file is None and stop_on_tcp_close and tcp_closed:
                print("[PASS] Held TCP flow closed during managed recovery", flush=True)
                return sent, received, sent_bytes, received_bytes

            if release_file is None and tcp_closed and udp_failed:
                print("[PASS] Held TCP and UDP flows ended during host shutdown", flush=True)
                return sent, received, sent_bytes, received_bytes
    finally:
        try:
            if tcp is not None:
                tcp.close()
        finally:
            if udp is not None:
                udp.close()

    # Reached only after an explicit release request and successful
    # closure of both locally owned sockets.
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    descriptor = os.open(release_file + ".ack", flags, 0o600)
    with os.fdopen(descriptor, "w", encoding="ascii") as marker:
        marker.write("released\n")

    print("[PASS] Recovery hold sockets explicitly released", flush=True)
    return sent, received, sent_bytes, received_bytes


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
        choices=("initial", "capacity", "recovered", "hold", "shutdown"),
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
    parser.add_argument("--gateway", type=ipaddress.IPv4Address)
    parser.add_argument("--local-dns-name")
    parser.add_argument("--expected-ipv4", type=ipaddress.IPv4Address)
    parser.add_argument("--ready-file")
    parser.add_argument(
        "--release-file",
        help="Explicit recovery hold release marker",
    )
    parser.add_argument("--receipt-token")
    parser.add_argument(
        "--wait-for-tcp-release",
        action="store_true",
        help="Permit bounded TCP readmission retries between capacity probes",
    )
    parser.add_argument("--udp-denied", type=endpoint)
    parser.add_argument("--dns-rcode", type=int, choices=range(16), default=3)
    parser.add_argument(
        "--shutdown-keepalive-interval",
        type=float,
        default=15,
        help="Seconds between authorized UDP shutdown-flow probes (1-30)",
    )

    parser.add_argument(
        "--validate-only",
        action="store_true",
        help="Validate probe configuration without network operations",
    )
    args = parser.parse_args()

    if args.wait_for_tcp_release and args.phase not in ("initial", "recovered"):
        parser.error("TCP release wait requires initial or recovered probes")

    if args.phase in ("initial", "capacity", "recovered", "hold", "shutdown"):
        if len(set(args.tcp_allowed)) < 2:
            parser.error("Two distinct authorized TCP endpoints are required")

    if args.phase == "capacity" and not all((
        args.gateway, args.local_dns_name, args.expected_ipv4,
    )):
        parser.error("Capacity phase requires local gateway DNS settings")

    if args.release_file and args.phase != "hold":
        parser.error("Explicit release requires recovery hold phase")

    if args.phase == "hold" and not args.ready_file:
        parser.error("Recovery hold phase requires a fresh readiness file")

    if args.phase == "shutdown" and not args.validate_only:
        if not args.receipt_token or not re.fullmatch(r"[a-f0-9]{32}", args.receipt_token):
            parser.error("Shutdown phase requires a host-issued 32-character nonce")

    if args.phase == "initial":
        if not all((args.tcp_denied, args.udp_echo, args.udp_denied)):
            parser.error("Initial phase requires echo and denied endpoints")

        if args.tcp_denied in args.tcp_allowed:
            parser.error("TCP allowed and denied endpoints must differ")

        if args.udp_denied == args.udp_allowed:
            parser.error("UDP allowed and denied endpoints must differ")

    if not 1 <= args.shutdown_keepalive_interval <= 30:
        parser.error("shutdown keepalive interval must be between 1 and 30 seconds")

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
        for index, target in enumerate(args.tcp_allowed):
            tcp_probe(
                target,
                source,
                wait_for_release=args.wait_for_tcp_release and index > 0,
            )

    if args.phase == "initial":
        tcp_probe(args.tcp_denied, source, denied=True)

    if args.phase == "initial":
        udp_denied_probe(args.udp_denied, source)

    if args.phase == "capacity":
        run_external_capacity_probes(args, source)

        local_http_capacity_probe(str(args.gateway))
        local_dns_tcp_capacity_probe(
            str(args.gateway), args.local_dns_name, str(args.expected_ipv4),
        )
        local_dns_udp_probe(
            str(args.gateway), source,
            args.local_dns_name, str(args.expected_ipv4),
        )
        print(
            "[PASS] Capacity attempts complete; host rejection and metric evidence is still required",
            flush=True,
        )

    if args.phase in ("hold", "shutdown"):
        transfer = hold_tcp_udp_flows(
            args.tcp_allowed[0],
            args.udp_allowed,
            source,
            args.dns_rcode,
            keepalive_interval=args.shutdown_keepalive_interval,
            ready_file=args.ready_file if args.phase == "hold" else None,
            stop_on_tcp_close=args.phase == "hold",
            receipt_token=args.receipt_token if args.phase == "shutdown" else None,
            release_file=args.release_file if args.phase == "hold" else None,
        )
    elif args.phase == "recovered":
        transfer = udp_dns_probe(
            args.udp_allowed,
            source,
            count=1,
            expected_rcode=args.dns_rcode,
        )
    elif args.phase == "initial":
        transfer = udp_dns_probe(
            args.udp_allowed,
            source,
            count=3,
            expected_rcode=args.dns_rcode,
            after_transfer=wait_for_udp_idle_timeout,
        )

    print(f"PASS: {args.phase} network probes completed.")

    if args.phase == "shutdown":
        print("SHUTDOWN-COMPLETE", args.receipt_token, *transfer, flush=True)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError) as error:
        print(f"[FAIL] {error}", file=sys.stderr)
        sys.exit(1)
