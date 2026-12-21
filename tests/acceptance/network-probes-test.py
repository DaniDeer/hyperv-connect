#!/usr/bin/env python3
"""Regression tests for native acceptance network probes."""

import argparse
import contextlib
import importlib.util
import io
from pathlib import Path
import socket
import struct
import subprocess
import sys
import threading
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    "network_probes",
    Path(__file__).with_name("network-probes.py"),
)
probes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probes)

LOOPBACK = "127.0.0.1"


def dns_response(transaction_id, flags=0x8183):
    return (
        struct.pack("!HHHHHH", transaction_id, flags, 1, 0, 0, 0)
        + probes.DNS_NAME
        + struct.pack("!HH", 1, 1)
    )


class SynchronizationTests(unittest.TestCase):
    def invoke(self, response):
        return subprocess.run(
            [
                sys.executable,
                "-B",
                "-c",
                (
                    "import runpy, sys; "
                    "runpy.run_path(sys.argv[1])"
                    "['confirm_idle_timeout']()"
                ),
                str(Path(__file__).with_name("network-probes.py")),
            ],
            input=response,
            capture_output=True,
            timeout=5,
        )

    def assert_confirmed(self, response):
        result = self.invoke(response)

        self.assertEqual(
            result.returncode,
            0,
            result.stderr.decode(),
        )

    def assert_rejected(self, response):
        result = self.invoke(response)

        self.assertNotEqual(result.returncode, 0)
        self.assertIn(
            b"UDP idle synchronization not confirmed",
            result.stderr,
        )

    def test_confirmation_lf(self):
        self.assert_confirmed(b"YES\n")

    def test_confirmation_crlf(self):
        self.assert_confirmed(b"YES\r\n")

    def test_negative_confirmation(self):
        self.assert_rejected(b"NO\n")

    def test_empty_confirmation(self):
        self.assert_rejected(b"\n")

    def test_confirmation_eof(self):
        self.assert_rejected(b"")

    def test_confirmation_with_extra_characters(self):
        for response in (
            b"YESx\n",
            b" YES\n",
            b"YES \n",
            b"yes\n",
        ):
            with self.subTest(response=response):
                self.assert_rejected(response)

    def test_confirmation_timeout(self):
        with (
            patch.object(probes.select, "select", return_value=([], [], [])) as wait,
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaisesRegex(
                RuntimeError,
                "UDP idle synchronization timeout",
            ):
                probes.confirm_idle_timeout()

        wait.assert_called_once()

        readers, writers, errors, remaining = wait.call_args.args

        self.assertEqual(readers, [probes.sys.stdin])
        self.assertEqual(writers, [])
        self.assertEqual(errors, [])
        self.assertGreater(remaining, 0)
        self.assertLessEqual(remaining, 300)

    def test_confirmation_without_line_ending(self):
        self.assert_rejected(b"YES")

    def test_partial_confirmation_deadline(self):
        command = [
            sys.executable,
            "-B",
            "-c",
            (
                "import runpy, sys; "
                "runpy.run_path(sys.argv[1])"
                "['confirm_idle_timeout'](0.2)"
            ),
            str(Path(__file__).with_name("network-probes.py")),
        ]

        with subprocess.Popen(
            command,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        ) as process:
            try:
                process.stdin.write(b"YES")
                process.stdin.flush()

                result = process.wait(timeout=3)

                self.assertNotEqual(result, 0)
                self.assertIn(
                    b"UDP idle synchronization timeout",
                    process.stderr.read(),
                )
            finally:
                if process.poll() is None:
                    process.kill()
                    process.wait()


class NetworkProbeTests(unittest.TestCase):
    def setUp(self):
        output = contextlib.redirect_stdout(io.StringIO())
        output.__enter__()
        self.addCleanup(output.__exit__, None, None, None)

    def test_endpoint(self):
        self.assertEqual(
            probes.endpoint("127.0.0.1:53"),
            (LOOPBACK, 53),
        )

    def test_invalid_endpoints(self):
        for value in (
            "",
            "localhost:53",
            "127.0.0.1",
            "127.0.0.1:0",
            "127.0.0.1:65536",
            "127.0.0.1:abc",
            "256.0.0.1:53",
            "[::1]:53",
        ):
            with self.subTest(value=value):
                with self.assertRaises(argparse.ArgumentTypeError):
                    probes.endpoint(value)

    def test_dns_query(self):
        query = probes.dns_query(1234)

        self.assertEqual(len(query), 33)
        self.assertEqual(
            struct.unpack("!HHHHHH", query[:12]),
            (1234, 0x0100, 1, 0, 0, 0),
        )
        self.assertEqual(query[12:-4], probes.DNS_NAME)
        self.assertEqual(query[-4:], struct.pack("!HH", 1, 1))

    def test_dns_response(self):
        probes.validate_dns_response(dns_response(1234), 1234, 3)

    def test_invalid_dns_responses(self):
        cases = (
            (b"", "Incomplete"),
            (dns_response(4321), "transaction ID"),
            (dns_response(1234, 0x0103), "Expected DNS response"),
            (dns_response(1234, 0x8383), "Truncated"),
            (dns_response(1234, 0x8180), "response code"),
        )

        for response, message in cases:
            with self.subTest(message=message):
                with self.assertRaisesRegex(RuntimeError, message):
                    probes.validate_dns_response(response, 1234, 3)


    def test_dns_compressed_answer(self):
        response = (
            struct.pack("!HHHHHH", 1234, 0x8180, 1, 1, 0, 0)
            + probes.DNS_NAME
            + struct.pack("!HH", 1, 1)
            + bytes.fromhex("c00c")
            + struct.pack("!HHIH", 1, 1, 60, 4)
            + socket.inet_aton("192.0.2.10")
        )

        probes.validate_dns_response(response, 1234, 0)

    def test_dns_question_contract(self):
        valid = dns_response(1234)

        cases = (
            (valid[:12], "Incomplete DNS name"),
            (valid[:-1], "Incomplete DNS question"),
            (
                valid[:12] + valid[12:].replace(
                    b"example", b"another",
                ),
                "Unexpected DNS question name",
            ),
            (
                valid[:-4] + struct.pack("!HH", 28, 1),
                "Unexpected DNS question type or class",
            ),
            (
                valid[:-4] + struct.pack("!HH", 1, 3),
                "Unexpected DNS question type or class",
            ),
            (
                dns_response(1234, 0x8983),
                "Unexpected DNS opcode",
            ),
            (
                valid[:4] + struct.pack("!H", 0) + valid[6:],
                "Unexpected DNS question count",
            ),
            (
                valid[:4] + struct.pack("!H", 2) + valid[6:],
                "Unexpected DNS question count",
            ),
            (
                valid + b"unexpected",
                "Unexpected trailing DNS data",
            ),
        )

        for response, message in cases:
            with self.subTest(message=message):
                with self.assertRaisesRegex(RuntimeError, message):
                    probes.validate_dns_response(response, 1234, 3)

    def test_dns_resource_record_contract(self):
        question = probes.DNS_NAME + struct.pack("!HH", 1, 1)

        prefix = (
            struct.pack("!HHHHHH", 1234, 0x8183, 1, 1, 0, 0)
            + question
        )

        cases = (
            (b"", "Incomplete DNS name"),
            (bytes.fromhex("c0"), "Incomplete DNS compression pointer"),
            (bytes.fromhex("c0ff"), "Invalid DNS compression pointer"),
            (bytes.fromhex("c000"), "Invalid DNS compression pointer"),
            (bytes.fromhex("40"), "Invalid DNS label length"),
            (bytes.fromhex("03") + b"a", "Incomplete DNS label"),
            (bytes.fromhex("c00c"), "Incomplete DNS resource record"),
            (
                bytes.fromhex("c00c")
                + struct.pack("!HHIH", 1, 1, 60, 4)
                + bytes.fromhex("01"),
                "Incomplete DNS resource data",
            ),
        )

        for record, message in cases:
            with self.subTest(message=message):
                with self.assertRaisesRegex(RuntimeError, message):
                    probes.validate_dns_response(
                        prefix + record, 1234, 3,
                    )

    def test_dns_case_insensitive_question_name(self):
        response = dns_response(1234).replace(
            b"example", b"EXAMPLE",
        )

        probes.validate_dns_response(response, 1234, 3)

    def test_tcp_allowed(self):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((LOOPBACK, 0))
            server.listen(1)
            server.settimeout(2)

            probes.tcp_probe(server.getsockname(), LOOPBACK)

            connection, address = server.accept()

            with connection:
                self.assertEqual(address[0], LOOPBACK)

    def test_tcp_denied(self):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((LOOPBACK, 0))

            probes.tcp_probe(
                server.getsockname(),
                LOOPBACK,
                denied=True,
            )

    def test_tcp_unexpected_success(self):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((LOOPBACK, 0))
            server.listen(1)

            with self.assertRaisesRegex(RuntimeError, "Unexpected TCP"):
                probes.tcp_probe(
                    server.getsockname(),
                    LOOPBACK,
                    denied=True,
                )

    def run_udp_server(self, count, responder, client):
        peers = []
        errors = []

        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as server:
            server.bind((LOOPBACK, 0))
            server.settimeout(2)

            def serve():
                try:
                    for _ in range(count):
                        request, peer = server.recvfrom(4096)
                        peers.append(peer)
                        server.sendto(responder(request), peer)
                except Exception as error:
                    errors.append(error)

            worker = threading.Thread(target=serve)
            worker.start()

            try:
                client(server.getsockname())
            finally:
                worker.join(timeout=3)

            self.assertFalse(worker.is_alive())
            self.assertEqual(errors, [])
            self.assertEqual(len(peers), count)

        return peers

    def test_udp_echo(self):
        self.run_udp_server(
            1,
            lambda request: request,
            lambda target: probes.udp_echo(target, LOOPBACK),
        )

    def test_udp_dns_same_socket(self):
        def respond(request):
            transaction_id = struct.unpack("!H", request[:2])[0]
            return dns_response(transaction_id)

        output = io.StringIO()

        with contextlib.redirect_stdout(output):
            peers = self.run_udp_server(
                3,
                respond,
                lambda target: probes.udp_dns_probe(
                    target,
                    LOOPBACK,
                    count=3,
                    expected_rcode=3,
                ),
            )

        self.assertEqual(len(set(peers)), 1)
        self.assertIn("Sent datagrams: 3", output.getvalue())
        self.assertIn("Received datagrams: 3", output.getvalue())
        self.assertIn("Sent bytes: 99", output.getvalue())
        self.assertIn("Received bytes: 99", output.getvalue())

    def test_udp_dns_reuse_after_checkpoint(self):
        requests = []
        checkpoints = []

        def respond(request):
            requests.append(request)
            transaction_id = struct.unpack("!H", request[:2])[0]
            return dns_response(transaction_id)

        def checkpoint():
            checkpoints.append(len(requests))
            self.assertEqual(len(requests), 3)

        output = io.StringIO()

        with contextlib.redirect_stdout(output):
            peers = self.run_udp_server(
                4,
                respond,
                lambda target: probes.udp_dns_probe(
                    target,
                    LOOPBACK,
                    count=3,
                    expected_rcode=3,
                    after_transfer=checkpoint,
                ),
            )

        self.assertEqual(checkpoints, [3])
        self.assertEqual(len(set(peers)), 1)
        self.assertEqual(len(requests), 4)

        self.assertIn(
            "UDP transfer after idle timeout on same socket",
            output.getvalue(),
        )
        self.assertIn("Sent datagrams: 4", output.getvalue())
        self.assertIn("Received datagrams: 4", output.getvalue())
        self.assertIn("Sent bytes: 132", output.getvalue())
        self.assertIn("Received bytes: 132", output.getvalue())

    def test_udp_dns_checkpoint_failure_closes_socket(self):
        with patch.object(probes.socket, "socket") as factory:
            context = factory.return_value
            sock = context.__enter__.return_value

            sock.send.return_value = 33
            sock.recv.return_value = dns_response(1234)

            def checkpoint():
                raise RuntimeError("Checkpoint rejected")

            with patch.object(
                probes.secrets, "randbits", return_value=1234,
            ):
                with self.assertRaisesRegex(
                    RuntimeError, "Checkpoint rejected",
                ):
                    probes.udp_dns_probe(
                        (LOOPBACK, 53),
                        LOOPBACK,
                        count=3,
                        expected_rcode=3,
                        after_transfer=checkpoint,
                    )

            self.assertEqual(sock.send.call_count, 3)
            context.__exit__.assert_called_once()

    def test_udp_denied(self):
        with patch.object(probes.socket, "socket") as factory:
            sock = factory.return_value.__enter__.return_value
            sock.recv.side_effect = ConnectionRefusedError()

            probes.udp_denied_probe((LOOPBACK, 53), LOOPBACK)

    def test_udp_timeout_is_not_rejection(self):
        with patch.object(probes.socket, "socket") as factory:
            sock = factory.return_value.__enter__.return_value
            sock.recv.side_effect = TimeoutError()

            with self.assertRaises(TimeoutError):
                probes.udp_denied_probe((LOOPBACK, 53), LOOPBACK)

    def test_udp_unexpected_response(self):
        with patch.object(probes.socket, "socket") as factory:
            sock = factory.return_value.__enter__.return_value
            sock.recv.return_value = b"unexpected"

            with self.assertRaisesRegex(RuntimeError, "Unexpected response"):
                probes.udp_denied_probe((LOOPBACK, 53), LOOPBACK)


    def invoke_shutdown_probe(self, target):
        arguments = [
            "network-probes.py",
            "shutdown",
            "--source",
            LOOPBACK,
            "--udp-allowed",
            f"{target[0]}:{target[1]}",
            "--shutdown-keepalive-interval",
            "1",
        ]

        with patch.object(probes.sys, "argv", arguments):
            probes.main()

    def test_shutdown_transfer_receipt(self):
        def respond(request):
            transaction_id = struct.unpack("!H", request[:2])[0]
            return dns_response(transaction_id)

        output = io.StringIO()

        with contextlib.redirect_stdout(output):
            self.run_udp_server(
                1,
                respond,
                self.invoke_shutdown_probe,
            )

        receipts = [
            line
            for line in output.getvalue().splitlines()
            if line.startswith("SHUTDOWN-READY")
        ]

        self.assertEqual(len(receipts), 1)
        self.assertRegex(
            receipts[0],
            r"^SHUTDOWN-READY [1-9][0-9]* [1-9][0-9]* [1-9][0-9]* [1-9][0-9]*$",
        )
        self.assertIn(
            "Shutdown UDP flow ended during host shutdown",
            output.getvalue(),
        )

    def test_failed_shutdown_has_no_receipt(self):
        output = io.StringIO()

        def client(target):
            with self.assertRaises(RuntimeError):
                self.invoke_shutdown_probe(target)

        with contextlib.redirect_stdout(output):
            self.run_udp_server(
                1,
                lambda request: b"invalid",
                client,
            )

        self.assertNotIn(
            "SHUTDOWN-READY",
            output.getvalue(),
        )

    def test_other_phases_have_no_shutdown_receipt(self):
        for phase in ("initial", "recovered"):
            with self.subTest(phase=phase):
                arguments = argparse.Namespace(
                    phase=phase,
                    validate_only=False,
                    source=LOOPBACK,
                    tcp_allowed=[(LOOPBACK, 80)],
                    tcp_denied=(LOOPBACK, 81),
                    udp_echo=(LOOPBACK, 9000),
                    udp_allowed=(LOOPBACK, 53),
                    udp_denied=(LOOPBACK, 54),
                    dns_rcode=3,
                    shutdown_keepalive_interval=0.01,
                )

                output = io.StringIO()

                with (
                    patch.object(
                        probes, "parse_args",
                        return_value=arguments,
                    ),
                    patch.object(probes, "tcp_probe"),
                    patch.object(probes, "udp_echo"),
                    patch.object(probes, "udp_denied_probe"),
                    patch.object(
                        probes, "udp_dns_probe",
                        return_value=(1, 1, 33, 123),
                    ),
                    contextlib.redirect_stdout(output),
                ):
                    probes.main()

                self.assertNotIn(
                    "SHUTDOWN-READY",
                    output.getvalue(),
                )

    def test_validation_only_has_no_shutdown_receipt(self):
        arguments = [
            "network-probes.py",
            "shutdown",
            "--source",
            LOOPBACK,
            "--udp-allowed",
            "127.0.0.1:53",
            "--validate-only",
        ]

        output = io.StringIO()

        with (
            patch.object(probes.sys, "argv", arguments),
            patch.object(probes, "udp_dns_probe") as transfer,
            patch.object(probes, "hold_udp_dns_flow") as hold,
            contextlib.redirect_stdout(output),
        ):
            probes.main()

        transfer.assert_not_called()
        hold.assert_not_called()
        self.assertNotIn(
            "SHUTDOWN-READY",
            output.getvalue(),
        )


if __name__ == "__main__":
    unittest.main(verbosity=2)
