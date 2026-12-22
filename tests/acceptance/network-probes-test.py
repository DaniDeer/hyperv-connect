#!/usr/bin/env python3
"""Regression tests for native acceptance network probes."""

import argparse
import contextlib
import errno
import importlib.util
import io
from pathlib import Path
import socket
import struct
import sys
import tempfile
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


class CapacityProbeTests(unittest.TestCase):
    def test_idle_wait_uses_timeout_plus_grace(self):
        with patch.object(probes.time, "sleep") as sleep:
            probes.wait_for_udp_idle_timeout()

        sleep.assert_called_once_with(65)

    def test_external_capacity_keeps_both_protocols_active_and_checks_readmission(self):
        tcp_admitted = unittest.mock.MagicMock()
        tcp_extra = unittest.mock.MagicMock()
        tcp_extra.__enter__.return_value.connect.side_effect = ConnectionResetError()
        udp_admitted = unittest.mock.MagicMock()
        udp_extra = unittest.mock.MagicMock()
        udp_readmitted = unittest.mock.MagicMock()
        sockets = [
            tcp_admitted,
            udp_admitted,
            tcp_extra,
            udp_extra,
            udp_readmitted,
        ]
        args = argparse.Namespace(
            tcp_allowed=[(LOOPBACK, 443), (LOOPBACK, 8443)],
            udp_allowed=(LOOPBACK, 53),
            dns_rcode=3,
        )

        with (
            patch.object(probes.socket, "socket", side_effect=sockets),
            patch.object(
                probes,
                "udp_dns_exchange",
                side_effect=[(33, 40), TimeoutError(), (33, 40), (33, 40)],
            ),
            patch.object(probes, "wait_for_udp_idle_timeout") as idle_wait,
            patch.object(probes.time, "sleep") as sleep,
            patch.object(probes.select, "select", return_value=([], [], [])),
            patch.object(probes, "tcp_probe") as tcp_probe,
            contextlib.redirect_stdout(io.StringIO()),
        ):
            probes.run_external_capacity_probes(args, LOOPBACK)

        self.assertEqual(idle_wait.call_count, 3)
        sleep.assert_called_once_with(probes.CAPACITY_SNAPSHOT_GRACE)
        tcp_probe.assert_called_once_with(
            args.tcp_allowed[1], LOOPBACK, wait_for_release=True,
        )
        tcp_admitted.close.assert_called_once()
        udp_admitted.close.assert_called_once()
        udp_readmitted.__enter__.return_value.connect.assert_called_once_with(
            args.udp_allowed,
        )

    def test_udp_readmission_expires_before_next_recovery_phase(self):
        args = argparse.Namespace(
            tcp_allowed=[(LOOPBACK, 443), (LOOPBACK, 8443)],
            udp_allowed=(LOOPBACK, 53),
            dns_rcode=3,
        )
        events = []
        exchange_count = 0

        def wait_for_idle():
            events.append("idle")

        def exchange(sock, expected_rcode):
            nonlocal exchange_count
            exchange_count += 1
            events.append("udp")
            if exchange_count == 2:
                raise TimeoutError("capacity slot is occupied")
            return (33, 40)

        sockets = [
            unittest.mock.MagicMock(),
            unittest.mock.MagicMock(),
            unittest.mock.MagicMock(),
            unittest.mock.MagicMock(),
            unittest.mock.MagicMock(),
        ]
        sockets[2].__enter__.return_value.connect.side_effect = ConnectionResetError()

        with (
            patch.object(probes.socket, "socket", side_effect=sockets),
            patch.object(probes, "udp_dns_exchange", side_effect=exchange),
            patch.object(probes, "wait_for_udp_idle_timeout", side_effect=wait_for_idle),
            patch.object(probes.time, "sleep"),
            patch.object(probes.select, "select", return_value=([], [], [])),
            patch.object(probes, "tcp_probe"),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            probes.run_external_capacity_probes(args, LOOPBACK)

        self.assertEqual(events[0], "idle")
        self.assertEqual(events[-1], "idle")
        self.assertEqual(events[-2], "udp")

    def test_unexpected_tcp_capacity_admission_fails(self):
        args = argparse.Namespace(
            tcp_allowed=[(LOOPBACK, 443), (LOOPBACK, 8443)],
            udp_allowed=(LOOPBACK, 53),
            dns_rcode=3,
        )
        tcp_admitted = unittest.mock.MagicMock()
        udp_admitted = unittest.mock.MagicMock()
        tcp_extra = unittest.mock.MagicMock()
        udp_extra = unittest.mock.MagicMock()

        with (
            patch.object(probes, "wait_for_udp_idle_timeout"),
            patch.object(
                probes.socket,
                "socket",
                side_effect=[tcp_admitted, udp_admitted, tcp_extra, udp_extra],
            ),
            patch.object(probes, "udp_dns_exchange", return_value=(33, 40)),
            patch.object(probes.time, "sleep"),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaisesRegex(RuntimeError, "Unexpected additional TCP"):
                probes.run_external_capacity_probes(args, LOOPBACK)

        tcp_admitted.close.assert_called_once()
        udp_admitted.close.assert_called_once()

    def test_local_dns_names_and_expected_address(self):
        name = probes.encode_dns_name("Server.Example.Test")
        self.assertEqual(name, b"\x06server\x07example\x04test\x00")

        question = probes.encode_dns_name("server.example.test") + struct.pack("!HH", 1, 1)
        answer = b"\xc0\x0c" + struct.pack("!HHIH", 1, 1, 30, 4) + socket.inet_aton("192.0.2.10")
        response = (
            struct.pack("!HHHHHH", 42, 0x8180, 1, 1, 0, 0)
            + question + answer
        )

        probes.validate_dns_response(
            response,
            42,
            0,
            expected_name=(b"server", b"example", b"test"),
            expected_address="192.0.2.10",
        )

        with self.assertRaisesRegex(RuntimeError, "expected IPv4"):
            probes.validate_dns_response(
                response,
                42,
                0,
                expected_name=(b"server", b"example", b"test"),
                expected_address="192.0.2.11",
            )

    def test_http_request_waits_for_local_connection_capacity_release(self):
        failures = []
        body = b"PASS: native TCP networking\n"

        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((LOOPBACK, 0))
            server.listen(2)
            server.settimeout(4)

            def serve():
                try:
                    first, _ = server.accept()
                    with first:
                        request = bytearray()
                        while b"\r\n\r\n" not in request:
                            request.extend(first.recv(4096))
                        first.sendall(
                            b"HTTP/1.1 200 OK\r\n"
                            + f"Content-Length: {len(body)}\r\n".encode()
                            + b"Connection: keep-alive\r\n\r\n"
                            + body
                        )
                        self.assertEqual(first.recv(1), b"")

                    second, _ = server.accept()
                    with second:
                        request = bytearray()
                        while b"\r\n\r\n" not in request:
                            request.extend(second.recv(4096))
                        second.sendall(
                            b"HTTP/1.1 200 OK\r\n"
                            + f"Content-Length: {len(body)}\r\n".encode()
                            + b"Connection: close\r\n\r\n"
                            + body
                        )
                except Exception as error:
                    failures.append(error)

            worker = threading.Thread(target=serve)
            worker.start()
            try:
                with contextlib.redirect_stdout(io.StringIO()):
                    probes.local_http_capacity_probe(
                        LOOPBACK,
                        server.getsockname()[1],
                    )
            finally:
                worker.join(timeout=5)

        self.assertFalse(worker.is_alive())
        self.assertEqual(failures, [])

    def test_dns_tcp_connection_waits_for_capacity_release(self):
        failures = []
        answer = (
            b"\xc0\x0c"
            + struct.pack("!HHIH", 1, 1, 30, 4)
            + socket.inet_aton("192.0.2.10")
        )

        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((LOOPBACK, 0))
            server.listen(2)
            server.settimeout(4)

            def respond(conn):
                size = struct.unpack("!H", probes.read_exact(conn, 2))[0]
                query = probes.read_exact(conn, size)
                response = (
                    query[:2]
                    + struct.pack("!HHHHH", 0x8180, 1, 1, 0, 0)
                    + query[12:]
                    + answer
                )
                conn.sendall(struct.pack("!H", len(response)) + response)

            def serve():
                try:
                    first, _ = server.accept()
                    with first:
                        respond(first)
                        respond(first)
                        self.assertEqual(first.recv(1), b"")

                    second, _ = server.accept()
                    with second:
                        respond(second)
                except Exception as error:
                    failures.append(error)

            worker = threading.Thread(target=serve)
            worker.start()
            try:
                with contextlib.redirect_stdout(io.StringIO()):
                    probes.local_dns_tcp_capacity_probe(
                        LOOPBACK,
                        "server.example.test",
                        "192.0.2.10",
                        server.getsockname()[1],
                    )
            finally:
                worker.join(timeout=5)

        self.assertFalse(worker.is_alive())
        self.assertEqual(failures, [])

    def test_local_dns_udp_probe_checks_answer_without_proxy_state(self):
        def respond(request):
            question = request[12:]
            answer = (
                b"\xc0\x0c"
                + struct.pack("!HHIH", 1, 1, 30, 4)
                + socket.inet_aton("192.0.2.10")
            )
            return (
                request[:2]
                + struct.pack("!HHHHH", 0x8180, 1, 1, 0, 0)
                + question
                + answer
            )

        failures = []
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as server:
            server.bind((LOOPBACK, 0))
            server.settimeout(2)

            def serve():
                try:
                    request, peer = server.recvfrom(4096)
                    server.sendto(respond(request), peer)
                except Exception as error:
                    failures.append(error)

            worker = threading.Thread(target=serve)
            worker.start()
            with contextlib.redirect_stdout(io.StringIO()):
                probes.local_dns_udp_probe(
                    LOOPBACK,
                    LOOPBACK,
                    "server.example.test",
                    "192.0.2.10",
                    server.getsockname()[1],
                )
            worker.join(timeout=3)

        self.assertFalse(worker.is_alive())
        self.assertEqual(failures, [])

    def test_saturated_shutdown_hold_requires_and_closes_both_flows(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        tcp.recv.return_value = b""
        clock = iter((0.0, 0.0, 1.0, 1.0, 1.0, 1.0))

        with tempfile.TemporaryDirectory() as directory:
            ready = Path(directory) / "hold.ready"
            output = io.StringIO()
            with (
                patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
                patch.object(
                    probes,
                    "udp_dns_exchange",
                    side_effect=[(33, 40), OSError("runtime stopped")],
                ),
                patch.object(probes.select, "select", return_value=([tcp], [], [])),
                patch.object(probes.time, "sleep"),
                patch.object(probes.time, "monotonic", side_effect=lambda: next(clock)),
                contextlib.redirect_stdout(output),
            ):
                sent, received, sent_bytes, received_bytes = probes.hold_tcp_udp_flows(
                    (LOOPBACK, 443),
                    (LOOPBACK, 53),
                    LOOPBACK,
                    3,
                    keepalive_interval=1,
                    ready_file=str(ready),
                    receipt_token="0123456789abcdef0123456789abcdef",
                )

            self.assertEqual(ready.read_text(), "tcp-and-udp-admitted\n")
            self.assertEqual((sent, received, sent_bytes, received_bytes), (1, 1, 33, 40))
            self.assertIn(
                "SHUTDOWN-READY 0123456789abcdef0123456789abcdef 1 1 33 40",
                output.getvalue(),
            )

        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_recovery_hold_preserves_existing_readiness_evidence(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()

        with tempfile.TemporaryDirectory() as directory:
            ready = Path(directory) / "hold.ready"
            ready.write_text("pre-existing\n")
            with (
                patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
                patch.object(probes, "udp_dns_exchange", return_value=(33, 40)),
                contextlib.redirect_stdout(io.StringIO()),
            ):
                with self.assertRaises(FileExistsError):
                    probes.hold_tcp_udp_flows(
                        (LOOPBACK, 443),
                        (LOOPBACK, 53),
                        LOOPBACK,
                        3,
                        ready_file=str(ready),
                    )

            self.assertEqual(ready.read_text(), "pre-existing\n")

        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_recovery_hold_acknowledges_only_after_socket_release(self):
        for early_eof in (False, True):
            with self.subTest(early_eof=early_eof):
                tcp = unittest.mock.MagicMock()
                udp = unittest.mock.MagicMock()
                tcp.connect_ex.return_value = 0
                tcp.recv.return_value = b""

                with tempfile.TemporaryDirectory() as directory:
                    ready = Path(directory) / "hold.ready"
                    release = Path(directory) / "hold.release"
                    acknowledgement = Path(str(release) + ".ack")
                    now = [0.0]
                    polls = []
                    closed = []

                    def poll(*args):
                        self.assertFalse(acknowledgement.exists())
                        polls.append(len(polls) + 1)

                        if len(polls) == 1:
                            now[0] = 0.5
                            return ([tcp] if early_eof else [], [], [])

                        self.assertEqual(len(polls), 2)
                        now[0] = 2.0
                        release.write_text("release\n")
                        return ([], [], [])

                    def close_socket(protocol):
                        self.assertTrue(release.exists())
                        self.assertFalse(acknowledgement.exists())
                        closed.append(protocol)

                    tcp.close.side_effect = lambda: close_socket("tcp")
                    udp.close.side_effect = lambda: close_socket("udp")

                    with (
                        patch.object(
                            probes.socket, "socket", side_effect=[tcp, udp],
                        ),
                        patch.object(
                            probes, "udp_dns_exchange", return_value=(33, 40),
                        ) as exchange,
                        patch.object(probes.select, "select", side_effect=poll),
                        patch.object(
                            probes.time, "monotonic", side_effect=lambda: now[0],
                        ),
                        contextlib.redirect_stdout(io.StringIO()),
                    ):
                        transfer = probes.hold_tcp_udp_flows(
                            (LOOPBACK, 443),
                            (LOOPBACK, 53),
                            LOOPBACK,
                            3,
                            keepalive_interval=1,
                            ready_file=str(ready),
                            stop_on_tcp_close=True,
                            release_file=str(release),
                        )

                    self.assertEqual(polls, [1, 2])
                    self.assertEqual(transfer, (1, 1, 33, 40))
                    self.assertEqual(closed, ["tcp", "udp"])
                    self.assertEqual(acknowledgement.read_text(), "released\n")
                    self.assertEqual(ready.read_text(), "tcp-and-udp-admitted\n")
                    exchange.assert_called_once()
                    tcp.close.assert_called_once()
                    udp.close.assert_called_once()

    def test_recovery_hold_close_failure_prevents_acknowledgement(self):
        for failing_protocol in ("tcp", "udp"):
            with self.subTest(failing_protocol=failing_protocol):
                tcp = unittest.mock.MagicMock()
                udp = unittest.mock.MagicMock()
                tcp.connect_ex.return_value = 0

                failing_socket = tcp if failing_protocol == "tcp" else udp
                failing_socket.close.side_effect = OSError("close failed")

                with tempfile.TemporaryDirectory() as directory:
                    ready = Path(directory) / "hold.ready"
                    release = Path(directory) / "hold.release"
                    acknowledgement = Path(str(release) + ".ack")

                    def poll(*args):
                        release.write_text("release\n")
                        return ([], [], [])

                    with (
                        patch.object(
                            probes.socket, "socket", side_effect=[tcp, udp],
                        ),
                        patch.object(
                            probes, "udp_dns_exchange", return_value=(33, 40),
                        ) as exchange,
                        patch.object(probes.select, "select", side_effect=poll),
                        patch.object(probes.time, "monotonic", return_value=0.0),
                        contextlib.redirect_stdout(io.StringIO()),
                    ):
                        with self.assertRaisesRegex(OSError, "close failed"):
                            probes.hold_tcp_udp_flows(
                                (LOOPBACK, 443),
                                (LOOPBACK, 53),
                                LOOPBACK,
                                3,
                                ready_file=str(ready),
                                stop_on_tcp_close=True,
                                release_file=str(release),
                            )

                    self.assertFalse(acknowledgement.exists())
                    exchange.assert_called_once()
                    tcp.close.assert_called_once()
                    udp.close.assert_called_once()

    def test_recovery_hold_rejects_stale_release_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            ready = Path(directory) / "hold.ready"
            release = Path(directory) / "hold.release"
            acknowledgement = Path(str(release) + ".ack")

            for stale in (release, acknowledgement):
                with self.subTest(stale=stale.name):
                    stale.write_text("pre-existing\n")

                    with patch.object(probes.socket, "socket") as create_socket:
                        with self.assertRaisesRegex(
                            RuntimeError,
                            "Recovery hold release evidence already exists",
                        ):
                            probes.hold_tcp_udp_flows(
                                (LOOPBACK, 443),
                                (LOOPBACK, 53),
                                LOOPBACK,
                                3,
                                ready_file=str(ready),
                                stop_on_tcp_close=True,
                                release_file=str(release),
                            )

                    create_socket.assert_not_called()
                    self.assertFalse(ready.exists())
                    self.assertEqual(stale.read_text(), "pre-existing\n")

                    stale.unlink()

    def test_shutdown_receipt_precedes_keepalive_and_counts_later_exchange(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        tcp.recv.side_effect = [BlockingIOError(), b""]
        clock = iter((0, 0, 0, 1, 1, 1, 2, 2, 2, 2, 2))
        output = io.StringIO()
        with (
            patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
            patch.object(
                probes, "udp_dns_exchange",
                side_effect=[(33, 40), (33, 40), OSError("host shutdown")],
            ),
            patch.object(probes.select, "select", side_effect=[([tcp], [], []), ([tcp], [], [])]),
            patch.object(probes.time, "monotonic", side_effect=lambda: next(clock)),
            contextlib.redirect_stdout(output),
        ):
            transfer = probes.hold_tcp_udp_flows(
                (LOOPBACK, 443), (LOOPBACK, 53), LOOPBACK, 3,
                keepalive_interval=1,
                receipt_token="0123456789abcdef0123456789abcdef",
            )
        self.assertEqual(transfer, (2, 2, 66, 80))
        self.assertIn(
            "SHUTDOWN-READY 0123456789abcdef0123456789abcdef 1 1 33 40",
            output.getvalue(),
        )

    def test_tcp_pending_data_is_drained_before_terminal_close_detection(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        tcp.recv.side_effect = [b"queued-data", b""]

        with (
            patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
            patch.object(probes, "udp_dns_exchange", return_value=(33, 40)),
            patch.object(probes.select, "select", side_effect=[([tcp], [], []), ([tcp], [], [])]),
            patch.object(probes.time, "monotonic", return_value=0.0),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            result = probes.hold_tcp_udp_flows(
                (LOOPBACK, 443),
                (LOOPBACK, 53),
                LOOPBACK,
                3,
                stop_on_tcp_close=True,
            )

        self.assertEqual(result, (1, 1, 33, 40))
        tcp.setblocking.assert_called_once_with(False)
        self.assertEqual(tcp.recv.call_args_list[0].args, (65536,))
        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_udp_failure_uses_bounded_select_polling_and_cleanup(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        tcp.recv.side_effect = [BlockingIOError()]
        clock = iter((0.0,) * 8 + (600.0,))

        with (
            patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
            patch.object(
                probes,
                "udp_dns_exchange",
                side_effect=[(33, 40), OSError("udp ended")],
            ),
            patch.object(
                probes.select,
                "select",
                side_effect=[([tcp], [], []), ([], [], [])],
            ) as select_call,
            patch.object(probes.time, "monotonic", side_effect=lambda: next(clock)),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaisesRegex(RuntimeError, "Timed out waiting"):
                probes.hold_tcp_udp_flows(
                    (LOOPBACK, 443),
                    (LOOPBACK, 53),
                    LOOPBACK,
                    3,
                    keepalive_interval=0,
                )

        self.assertEqual(select_call.call_args_list[1].args[3], 1.0)
        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_saturated_shutdown_hold_timeout_closes_owned_flows(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        clock = iter((0.0, 0.0, 600.0))

        with (
            patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
            patch.object(probes, "udp_dns_exchange", return_value=(33, 40)),
            patch.object(probes.time, "sleep"),
            patch.object(probes.time, "monotonic", side_effect=lambda: next(clock)),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaisesRegex(RuntimeError, "Timed out waiting"):
                probes.hold_tcp_udp_flows(
                    (LOOPBACK, 443),
                    (LOOPBACK, 53),
                    LOOPBACK,
                    3,
                )

        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_udp_setup_failure_closes_admitted_tcp_and_udp_sockets(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = 0
        udp = unittest.mock.MagicMock()
        udp.connect.side_effect = OSError("UDP setup failed")

        with (
            patch.object(probes.socket, "socket", side_effect=[tcp, udp]),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaisesRegex(OSError, "UDP setup failed"):
                probes.hold_tcp_udp_flows(
                    (LOOPBACK, 443),
                    (LOOPBACK, 53),
                    LOOPBACK,
                    3,
                )

        tcp.close.assert_called_once()
        udp.close.assert_called_once()

    def test_synchronized_hold_does_not_retry_tcp_capacity_rejection(self):
        tcp = unittest.mock.MagicMock()
        tcp.connect_ex.return_value = errno.ECONNREFUSED
        output = io.StringIO()

        with (
            patch.object(probes.socket, "socket", return_value=tcp),
            patch.object(probes.time, "sleep") as sleep,
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(RuntimeError, "Unexpected TCP"):
                probes.hold_tcp_udp_flows(
                    (LOOPBACK, 443),
                    (LOOPBACK, 53),
                    LOOPBACK,
                    3,
                )

        tcp.close.assert_called_once()
        sleep.assert_not_called()
        self.assertNotIn("[PASS]", output.getvalue())

    def test_capacity_phase_requires_local_gateway(self):
        arguments = [
            "network-probes.py", "capacity",
            "--source", LOOPBACK,
            "--tcp-allowed", f"{LOOPBACK}:80",
            "--tcp-allowed", f"{LOOPBACK}:81",
            "--udp-allowed", f"{LOOPBACK}:53",
        ]

        with patch.object(probes.sys, "argv", arguments):
            with self.assertRaises(SystemExit):
                probes.parse_args()

    def test_capacity_phase_accepts_complete_local_gateway_profile(self):
        arguments = [
            "network-probes.py", "capacity",
            "--source", LOOPBACK,
            "--tcp-allowed", f"{LOOPBACK}:80",
            "--tcp-allowed", f"{LOOPBACK}:81",
            "--udp-allowed", f"{LOOPBACK}:53",
            "--gateway", LOOPBACK,
            "--local-dns-name", "server.example.test",
            "--expected-ipv4", "192.0.2.10",
        ]

        with patch.object(probes.sys, "argv", arguments):
            parsed = probes.parse_args()

        self.assertEqual(parsed.local_dns_name, "server.example.test")
        self.assertEqual(str(parsed.expected_ipv4), "192.0.2.10")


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

    def test_standard_tcp_refusal_is_not_retried(self):
        sock = unittest.mock.MagicMock()
        sock.connect_ex.side_effect = [errno.ECONNREFUSED, 0]

        output = io.StringIO()

        with (
            patch.object(probes.socket, "socket", return_value=sock),
            patch.object(probes.time, "sleep") as sleep,
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(
                RuntimeError,
                "Unexpected TCP connection result",
            ):
                probes.tcp_probe((LOOPBACK, 443), LOOPBACK)

        sock.connect_ex.assert_called_once()
        sock.close.assert_called_once()
        sleep.assert_not_called()
        self.assertNotIn("[PASS]", output.getvalue())

    def test_authorized_tcp_waits_for_one_session_slot_release(self):
        now = [0.0]
        release_at = 0.3
        attempts = []

        class OneSlotSocket:
            def settimeout(self, _timeout):
                pass

            def bind(self, _address):
                pass

            def connect_ex(self, _target):
                attempts.append(now[0])
                if now[0] < release_at:
                    return errno.ECONNREFUSED
                return 0

            def close(self):
                pass

        def sleep(delay):
            now[0] += delay

        output = io.StringIO()
        with (
            patch.object(probes.socket, "socket", side_effect=lambda *_: OneSlotSocket()),
            patch.object(probes.time, "monotonic", side_effect=lambda: now[0]),
            patch.object(probes.time, "sleep", side_effect=sleep) as sleep_call,
            contextlib.redirect_stdout(output),
        ):
            probes.tcp_probe((LOOPBACK, 443), LOOPBACK, wait_for_release=True)

        self.assertEqual(len(attempts), 3)
        self.assertGreaterEqual(attempts[-1], release_at)
        self.assertEqual(sleep_call.call_count, 2)
        self.assertIn("[WAIT]", output.getvalue())
        self.assertEqual(output.getvalue().count("[PASS]"), 1)

    def test_authorized_tcp_release_wait_fails_after_bounded_attempts(self):
        now = [0.0]
        attempts = []

        class OccupiedSlotSocket:
            def settimeout(self, _timeout):
                pass

            def bind(self, _address):
                pass

            def connect_ex(self, _target):
                attempts.append(now[0])
                return errno.ECONNREFUSED

            def close(self):
                pass

        def sleep(delay):
            now[0] += delay

        output = io.StringIO()
        with (
            patch.object(probes.socket, "socket", side_effect=lambda *_: OccupiedSlotSocket()),
            patch.object(probes.time, "monotonic", side_effect=lambda: now[0]),
            patch.object(probes.time, "sleep", side_effect=sleep),
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(
                RuntimeError,
                "Timed out waiting for the authorized TCP session slot",
            ):
                probes.tcp_probe((LOOPBACK, 443), LOOPBACK, wait_for_release=True)

        self.assertEqual(len(attempts), probes.TCP_ADMISSION_MAX_ATTEMPTS)
        self.assertLessEqual(now[0], probes.TCP_ADMISSION_RELEASE_TIMEOUT)
        self.assertNotIn("[PASS]", output.getvalue())

    def test_authorized_tcp_does_not_retry_non_capacity_socket_errors(self):
        sock = unittest.mock.MagicMock()
        sock.connect_ex.return_value = errno.EHOSTUNREACH
        output = io.StringIO()

        with (
            patch.object(probes.socket, "socket", return_value=sock),
            patch.object(probes.time, "sleep") as sleep,
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(RuntimeError, "Unexpected TCP"):
                probes.tcp_probe((LOOPBACK, 443), LOOPBACK, wait_for_release=True)

        sock.close.assert_called_once()
        sleep.assert_not_called()
        self.assertNotIn("[PASS]", output.getvalue())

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
            "--tcp-allowed",
            "127.0.0.1:8081",
            "--tcp-allowed",
            "127.0.0.1:8082",
            "--shutdown-keepalive-interval",
            "1",
            "--receipt-token",
            "0123456789abcdef0123456789abcdef",
        ]

        with patch.object(probes.sys, "argv", arguments):
            probes.main()

    def test_shutdown_transfer_receipt(self):
        output = io.StringIO()
        def held(*args, **kwargs):
            print(
                "SHUTDOWN-READY 0123456789abcdef0123456789abcdef 1 1 40 80",
                flush=True,
            )
            return (2, 2, 40, 80)

        arguments = [
            "network-probes.py", "shutdown",
            "--source", LOOPBACK,
            "--udp-allowed", "127.0.0.1:53",
            "--tcp-allowed", "127.0.0.1:8081",
            "--tcp-allowed", "127.0.0.1:8082",
            "--shutdown-keepalive-interval", "1",
            "--receipt-token", "0123456789abcdef0123456789abcdef",
        ]

        with (
            patch.object(probes.sys, "argv", arguments),
            patch.object(probes, "hold_tcp_udp_flows", side_effect=held),
            contextlib.redirect_stdout(output),
        ):
            probes.main()

        receipts = [
            line
            for line in output.getvalue().splitlines()
            if line.startswith("SHUTDOWN-READY")
        ]

        self.assertEqual(len(receipts), 1)
        self.assertRegex(
            receipts[0],
            r"^SHUTDOWN-READY 0123456789abcdef0123456789abcdef 1 1 40 80$",
        )
        self.assertIn(
            "SHUTDOWN-COMPLETE 0123456789abcdef0123456789abcdef 2 2 40 80",
            output.getvalue(),
        )
        self.assertIn("PASS: shutdown network probes completed", output.getvalue())

    def test_failed_shutdown_has_no_receipt(self):
        output = io.StringIO()
        arguments = [
            "network-probes.py", "shutdown",
            "--source", LOOPBACK,
            "--udp-allowed", "127.0.0.1:53",
            "--tcp-allowed", "127.0.0.1:8081",
            "--tcp-allowed", "127.0.0.1:8082",
            "--receipt-token", "0123456789abcdef0123456789abcdef",
        ]

        with (
            patch.object(probes.sys, "argv", arguments),
            patch.object(
                probes,
                "hold_tcp_udp_flows",
                side_effect=RuntimeError("fixture failure"),
            ),
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(RuntimeError, "fixture failure"):
                probes.main()

        self.assertNotIn(
            "SHUTDOWN-READY",
            output.getvalue(),
        )

    def test_sequential_tcp_retry_is_capacity_only(self):
        targets = [(LOOPBACK, 8080), (LOOPBACK, 9090)]

        for phase in ("initial", "recovered"):
            for capacity in (False, True):
                with self.subTest(phase=phase, capacity=capacity):
                    arguments = argparse.Namespace(
                        phase=phase,
                        validate_only=False,
                        source=LOOPBACK,
                        tcp_allowed=targets,
                        tcp_denied=(LOOPBACK, 81),
                        udp_echo=(LOOPBACK, 9000),
                        udp_allowed=(LOOPBACK, 53),
                        udp_denied=(LOOPBACK, 54),
                        dns_rcode=3,
                        wait_for_tcp_release=capacity,
                    )

                    with (
                        patch.object(
                            probes, "parse_args", return_value=arguments,
                        ),
                        patch.object(probes, "tcp_probe") as tcp_probe,
                        patch.object(probes, "udp_echo"),
                        patch.object(probes, "udp_denied_probe"),
                        patch.object(probes, "udp_dns_probe"),
                        contextlib.redirect_stdout(io.StringIO()),
                    ):
                        probes.main()

                    expected = [
                        unittest.mock.call(
                            targets[0], LOOPBACK, wait_for_release=False,
                        ),
                        unittest.mock.call(
                            targets[1], LOOPBACK, wait_for_release=capacity,
                        ),
                    ]

                    if phase == "initial":
                        expected.append(
                            unittest.mock.call(
                                arguments.tcp_denied, LOOPBACK, denied=True,
                            )
                        )

                    self.assertEqual(tcp_probe.call_args_list, expected)

    def test_first_capacity_tcp_refusal_aborts_phase(self):
        arguments = argparse.Namespace(
            phase="initial",
            validate_only=False,
            source=LOOPBACK,
            tcp_allowed=[(LOOPBACK, 8080), (LOOPBACK, 9090)],
            tcp_denied=(LOOPBACK, 81),
            udp_echo=(LOOPBACK, 9000),
            udp_allowed=(LOOPBACK, 53),
            udp_denied=(LOOPBACK, 54),
            dns_rcode=3,
            wait_for_tcp_release=True,
        )

        sock = unittest.mock.MagicMock()
        sock.connect_ex.side_effect = [errno.ECONNREFUSED, 0]

        output = io.StringIO()

        with (
            patch.object(probes, "parse_args", return_value=arguments),
            patch.object(probes.socket, "socket", return_value=sock),
            patch.object(probes, "udp_echo"),
            patch.object(probes, "udp_dns_probe") as udp_probe,
            patch.object(probes, "udp_denied_probe") as denied_probe,
            patch.object(probes.time, "sleep") as sleep,
            contextlib.redirect_stdout(output),
        ):
            with self.assertRaisesRegex(
                RuntimeError, "Unexpected TCP connection result",
            ):
                probes.main()

        sock.connect_ex.assert_called_once()
        sleep.assert_not_called()
        udp_probe.assert_not_called()
        denied_probe.assert_not_called()
        self.assertNotIn("[PASS]", output.getvalue())

    def test_other_phases_have_no_shutdown_receipt(self):
        for phase in ("initial", "recovered"):
            with self.subTest(phase=phase):
                arguments = argparse.Namespace(
                    phase=phase,
                    validate_only=False,
                    wait_for_tcp_release=False,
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
                    patch.object(probes, "run_external_capacity_probes"),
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
            "--tcp-allowed",
            "127.0.0.1:80",
            "--tcp-allowed",
            "127.0.0.1:81",
            "--validate-only",
        ]

        output = io.StringIO()

        with (
            patch.object(probes.sys, "argv", arguments),
            patch.object(probes, "udp_dns_probe") as transfer,
            patch.object(probes, "hold_tcp_udp_flows") as hold,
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
