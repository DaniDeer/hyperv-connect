"""Regression tests for isolated performance measurements."""

import contextlib
import runpy
import socketserver
import threading
import unittest
from pathlib import Path


MODULE = runpy.run_path(
    str(Path(__file__).with_name("network-performance.py"))
)

measure_phase = MODULE["measure_phase"]
percentile = MODULE["percentile"]


class TCPHandler(socketserver.BaseRequestHandler):
    def handle(self):
        while True:
            data = self.request.recv(65536)

            if not data:
                return

            self.request.sendall(data)


class UDPHandler(socketserver.BaseRequestHandler):
    def handle(self):
        data, connection = self.request
        connection.sendto(data, self.client_address)


class UDPDropHandler(socketserver.BaseRequestHandler):
    def handle(self):
        pass


@contextlib.contextmanager
def echo_server(protocol, handler):
    server_type = (
        socketserver.ThreadingTCPServer
        if protocol == "tcp"
        else socketserver.UDPServer
    )

    with server_type(("127.0.0.1", 0), handler) as server:
        worker = threading.Thread(target=server.serve_forever)
        worker.start()

        try:
            yield server.server_address
        finally:
            server.shutdown()
            worker.join()


class PerformanceTests(unittest.TestCase):
    def test_percentiles(self):
        values = [1_000_000, 2_000_000, 3_000_000, 4_000_000]

        self.assertEqual(percentile(values, 0.50), 2)
        self.assertEqual(percentile(values, 0.95), 4)
        self.assertEqual(percentile(values, 0.99), 4)

    def test_empty_percentile(self):
        self.assertIsNone(percentile([], 0.99))

    def verify_transfer(self, protocol, handler, workers):
        with echo_server(protocol, handler) as endpoint:
            result = measure_phase(
                protocol,
                endpoint,
                "127.0.0.1",
                1200,
                workers,
                0.2,
            )

        self.assertEqual(result["workers"], workers)
        self.assertGreater(result["requests"], 0)
        self.assertEqual(result["requests"], result["responses"])
        self.assertEqual(result["timeouts"], 0)
        self.assertGreater(result["bidirectional_goodput_mb_s"], 0)
        self.assertGreaterEqual(
            result["rtt_p99_ms"],
            result["rtt_p50_ms"],
        )

    def test_tcp_single(self):
        self.verify_transfer("tcp", TCPHandler, 1)

    def test_tcp_parallel(self):
        self.verify_transfer("tcp", TCPHandler, 4)

    def test_udp_single(self):
        self.verify_transfer("udp", UDPHandler, 1)

    def test_udp_parallel(self):
        self.verify_transfer("udp", UDPHandler, 4)

    def test_missing_udp_response(self):
        with echo_server("udp", UDPDropHandler) as endpoint:
            with self.assertRaisesRegex(
                RuntimeError,
                "No successful transfers",
            ):
                measure_phase(
                    "udp",
                    endpoint,
                    "127.0.0.1",
                    1200,
                    1,
                    0.1,
                )


if __name__ == "__main__":
    unittest.main(verbosity=2)
