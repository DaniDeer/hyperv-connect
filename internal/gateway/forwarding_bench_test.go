package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

type forwardingBenchmarkFixture struct {
	host    *forwardingHostFixture
	runtime *testRuntimeFixture
	client  *stack.Stack
	address tcpip.FullAddress
}

func newForwardingBenchmarkFixture(
	b *testing.B,
) *forwardingBenchmarkFixture {
	b.Helper()

	host := newForwardingHostFixture(b)

	ctx, cancel := context.WithTimeout(
		b.Context(),
		2*time.Minute,
	)

	fixture := newTestRuntimeFixtureWithContext(
		b,
		ctx,
		cancel,
		host.policy,
		host.provider,
	)

	return &forwardingBenchmarkFixture{
		host:    host,
		runtime: fixture,
		client:  fixture.startEthernetClient(b),
		address: tcpip.FullAddress{
			NIC: 1,
			Addr: tcpip.AddrFrom4(
				host.destination.Addr().As4(),
			),
			Port: host.destination.Port(),
		},
	}
}

func (f *forwardingBenchmarkFixture) openTCP(
	b *testing.B,
) *gonet.TCPConn {
	b.Helper()

	conn, err := gonet.DialContextTCP(
		f.runtime.ctx,
		f.client,
		f.address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		b.Fatal(err)
	}

	if err := conn.SetDeadline(f.runtime.deadline); err != nil {
		_ = conn.Close()
		b.Fatal(err)
	}

	return conn
}

func (f *forwardingBenchmarkFixture) openUDP(
	b *testing.B,
) *gonet.UDPConn {
	b.Helper()

	conn, err := gonet.DialUDP(
		f.client,
		nil,
		&f.address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		b.Fatal(err)
	}

	if err := conn.SetDeadline(f.runtime.deadline); err != nil {
		_ = conn.Close()
		b.Fatal(err)
	}

	return conn
}

// benchmarkTCPEcho verifies a complete bidirectional
// transfer over the established TCP session.
func benchmarkTCPEcho(
	b *testing.B,
	conn net.Conn,
	payload, response []byte,
) {
	b.Helper()

	n, err := conn.Write(payload)
	if err != nil {
		b.Fatal(err)
	}

	if n != len(payload) {
		b.Fatal(io.ErrShortWrite)
	}

	if _, err := io.ReadFull(conn, response); err != nil {
		b.Fatal(err)
	}

	if !bytes.Equal(payload, response) {
		b.Fatal("TCP payload mismatch")
	}
}

// benchmarkUDPEcho preserves datagram boundaries.
func benchmarkUDPEcho(
	b *testing.B,
	conn net.Conn,
	payload, response []byte,
) {
	b.Helper()

	n, err := conn.Write(payload)
	if err != nil {
		b.Fatal(err)
	}

	if n != len(payload) {
		b.Fatal(io.ErrShortWrite)
	}

	n, err = conn.Read(response)
	if err != nil {
		b.Fatal(err)
	}

	if !bytes.Equal(payload, response[:n]) {
		b.Fatal("UDP payload mismatch")
	}
}

func finishBenchmarkTCP(
	b *testing.B,
	conn *gonet.TCPConn,
) {
	b.Helper()

	if err := conn.CloseWrite(); err != nil {
		b.Fatal(err)
	}

	var extra [1]byte

	n, err := conn.Read(extra[:])
	if n != 0 || !errors.Is(err, io.EOF) {
		b.Fatalf("unexpected TCP termination: n=%d err=%v", n, err)
	}
}

// waitForBenchmarkDrain ensures sequential session
// measurements include release of forwarding capacity.
func (f *forwardingBenchmarkFixture) waitForDrain(
	b *testing.B,
) {
	b.Helper()

	for f.runtime.runtime.lifecycle.Active() != 0 {
		if err := f.runtime.ctx.Err(); err != nil {
			b.Fatalf("forwarding drain: %v", err)
		}

		time.Sleep(100 * time.Microsecond)
	}
}

func BenchmarkForwardingTCPSession(b *testing.B) {
	for _, size := range []int{64, 1024} {
		b.Run(fmt.Sprintf("Payload%d", size), func(b *testing.B) {
			f := newForwardingBenchmarkFixture(b)

			payload := bytes.Repeat([]byte{0x5a}, size)
			response := make([]byte, size)

			b.ReportAllocs()
			b.SetBytes(2 * int64(size))

			for b.Loop() {
				func() {
					conn := f.openTCP(b)
					defer testutil.CloseResource(b, conn)

					benchmarkTCPEcho(b, conn, payload, response)
					finishBenchmarkTCP(b, conn)
				}()

				f.waitForDrain(b)
			}

			want := testutil.CheckedUint64(b, b.N)

			if got := f.host.tcpProvider.attempts.Load(); got != want {
				b.Fatalf("TCP native connections: got %d, want %d", got, want)
			}
		})
	}
}

func BenchmarkForwardingTCPTransfer(b *testing.B) {
	for _, size := range []int{64, 1024, 16384, 65536} {
		b.Run(fmt.Sprintf("Payload%d", size), func(b *testing.B) {
			f := newForwardingBenchmarkFixture(b)

			payload := bytes.Repeat([]byte{0x5a}, size)
			response := make([]byte, size)

			conn := f.openTCP(b)
			defer testutil.CloseResource(b, conn)

			// Establish forwarding before measuring transfers.
			benchmarkTCPEcho(b, conn, payload, response)

			b.ReportAllocs()
			b.SetBytes(2 * int64(size))

			for b.Loop() {
				benchmarkTCPEcho(b, conn, payload, response)
			}

			finishBenchmarkTCP(b, conn)
			f.waitForDrain(b)

			if got := f.host.tcpProvider.attempts.Load(); got != 1 {
				b.Fatalf("TCP session reuse: got %d native connections", got)
			}
		})
	}
}

func BenchmarkForwardingUDPTransfer(b *testing.B) {
	for _, size := range []int{64, 512, 1200} {
		b.Run(fmt.Sprintf("Payload%d", size), func(b *testing.B) {
			f := newForwardingBenchmarkFixture(b)

			payload := bytes.Repeat([]byte{0x5a}, size)
			response := make([]byte, size+1)

			conn := f.openUDP(b)
			defer testutil.CloseResource(b, conn)

			// Establish one UDP flow before measuring transfers.
			benchmarkUDPEcho(b, conn, payload, response)

			b.ReportAllocs()
			b.SetBytes(2 * int64(size))

			for b.Loop() {
				benchmarkUDPEcho(b, conn, payload, response)
			}

			if got := f.host.udpProvider.attempts.Load(); got != 1 {
				b.Fatalf("UDP flow reuse: got %d native connections", got)
			}
		})
	}
}
