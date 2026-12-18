"""Measure isolated native Hyper-V TCP and UDP echo workloads."""

import argparse
import concurrent.futures
import datetime
import json
import math
import socket
import struct
import time


GATEWAY = "192.168.127.1"
SOURCE = "192.168.127.2"


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def read_exact(connection, size):
    response = bytearray()

    while len(response) < size:
        data = connection.recv(size - len(response))

        if not data:
            raise RuntimeError("Unexpected TCP EOF")

        response.extend(data)

    return response


def percentile(values, fraction):
    if not values:
        return None

    index = max(0, math.ceil(len(values) * fraction) - 1)

    return round(values[index] / 1_000_000, 6)


def measure_worker(protocol, endpoint, source, size, duration):
    datagram = protocol == "udp"
    kind = socket.SOCK_DGRAM if datagram else socket.SOCK_STREAM

    sent = 0
    received = 0
    late = 0
    timings = []

    with socket.socket(socket.AF_INET, kind) as connection:
        connection.settimeout(1.0)
        connection.bind((source, 0))

        if not datagram:
            connection.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)

        connection.connect(endpoint)

        payload = b"x" * size
        deadline = time.monotonic() + duration

        while time.monotonic() < deadline:
            started = time.perf_counter_ns()

            if datagram:
                payload = struct.pack("!Q", sent) + b"x" * (size - 8)

                if connection.send(payload) != size:
                    raise RuntimeError("Incomplete UDP send")

                sent += 1
                receive_deadline = time.monotonic() + 0.25

                while True:
                    remaining = receive_deadline - time.monotonic()

                    if remaining <= 0:
                        break

                    connection.settimeout(remaining)

                    try:
                        response = connection.recv(size + 1)
                    except socket.timeout:
                        break

                    if response != payload:
                        if (
                            len(response) == size
                            and response[8:] == payload[8:]
                            and struct.unpack("!Q", response[:8])[0] < sent - 1
                        ):
                            late += 1
                            continue

                        raise RuntimeError("UDP payload mismatch")

                    received += 1
                    timings.append(time.perf_counter_ns() - started)
                    break

            else:
                connection.sendall(payload)
                sent += 1

                if read_exact(connection, size) != payload:
                    raise RuntimeError("TCP payload mismatch")

                received += 1
                timings.append(time.perf_counter_ns() - started)

        if not datagram:
            connection.shutdown(socket.SHUT_WR)

            if connection.recv(1):
                raise RuntimeError("Unexpected trailing TCP data")

    return sent, received, late, timings


def measure_phase(protocol, endpoint, source, size, workers, duration):
    timestamp = utc_now()
    started = time.monotonic()

    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        futures = [
            pool.submit(
                measure_worker,
                protocol,
                endpoint,
                source,
                size,
                duration,
            )
            for _ in range(workers)
        ]

        results = [future.result() for future in futures]

    elapsed = time.monotonic() - started

    sent = sum(result[0] for result in results)
    received = sum(result[1] for result in results)
    late = sum(result[2] for result in results)

    timings = sorted(
        value
        for result in results
        for value in result[3]
    )

    if sent == 0 or received == 0:
        raise RuntimeError("No successful transfers")

    return {
        "started_utc": timestamp,
        "finished_utc": utc_now(),
        "protocol": protocol,
        "workers": workers,
        "payload_bytes": size,
        "elapsed_seconds": round(elapsed, 6),
        "requests": sent,
        "responses": received,
        "timeouts": sent - received,
        "late_responses": late,
        "timeout_percent": round(100 * (sent - received) / sent, 6),
        "echo_operations_per_second": round(received / elapsed, 3),
        "bidirectional_goodput_mb_s": round(
            2 * received * size / elapsed / 1_000_000,
            3,
        ),
        "rtt_p50_ms": percentile(timings, 0.50),
        "rtt_p95_ms": percentile(timings, 0.95),
        "rtt_p99_ms": percentile(timings, 0.99),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)

    args = parser.parse_args()

    scenarios = [
        ("tcp", 9443, 64, 1),
        ("tcp", 9443, 16384, 1),
        ("tcp", 9443, 16384, 4),
        ("udp", 9000, 64, 1),
        ("udp", 9000, 1200, 1),
        ("udp", 9000, 1200, 4),
    ]

    with open(args.output, "x", encoding="utf-8") as report:
        print("Initial idle observation: 15 seconds", flush=True)
        time.sleep(15)

        for round_number in range(1, 4):
            for protocol, port, size, workers in scenarios:
                result = measure_phase(
                    protocol,
                    (GATEWAY, port),
                    SOURCE,
                    size,
                    workers,
                    3.0,
                )

                result["phase"] = "performance"
                result["round"] = round_number

                line = json.dumps(result)

                print(line, flush=True)
                report.write(line + "\n")
                report.flush()

        print("Sustained workload observation", flush=True)

        for round_number in range(1, 7):
            for protocol, port, size in [
                ("tcp", 9443, 16384),
                ("udp", 9000, 1200),
            ]:
                result = measure_phase(
                    protocol,
                    (GATEWAY, port),
                    SOURCE,
                    size,
                    4,
                    3.0,
                )

                result["phase"] = "sustained"
                result["round"] = round_number

                line = json.dumps(result)

                print(line, flush=True)
                report.write(line + "\n")
                report.flush()

        print("Final idle observation: 15 seconds", flush=True)
        time.sleep(15)

    print("PASS: Native performance measurements completed")


if __name__ == "__main__":
    main()
