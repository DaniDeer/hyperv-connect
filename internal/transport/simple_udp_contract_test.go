package transport

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

func newUDPContractFlow(t *testing.T) (
	relay.DatagramConnection,
	*net.UDPConn,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	t.Cleanup(cancel)

	peer, err := net.ListenUDP("udp4", &net.UDPAddr{
		IP: net.IPv4(127, 0, 0, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })

	if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}

	transport, err := NewSimpleUDP(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	conn, err := transport.ConnectUDP(
		ctx,
		peer.LocalAddr().(*net.UDPAddr).AddrPort(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn, peer
}

func TestUDPContractEmptyDatagram(t *testing.T) {
	conn, peer := newUDPContractFlow(t)

	if err := conn.Write([]byte{}); err != nil {
		t.Fatal(err)
	}

	buffer := make([]byte, 16)

	n, remote, err := peer.ReadFromUDP(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("expected empty datagram, got %d bytes", n)
	}

	if _, err := peer.WriteToUDP([]byte{}, remote); err != nil {
		t.Fatal(err)
	}

	data, err := conn.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("expected empty response, got %d bytes", len(data))
	}
}

func TestUDPContractDatagramBoundaries(t *testing.T) {
	conn, peer := newUDPContractFlow(t)

	payloads := [][]byte{
		[]byte("first"),
		bytes.Repeat([]byte{0x42}, 1200),
		bytes.Repeat([]byte{0x43}, 1472),
	}

	buffer := make([]byte, 65535)

	for _, payload := range payloads {
		if err := conn.Write(payload); err != nil {
			t.Fatal(err)
		}

		n, remote, err := peer.ReadFromUDP(buffer)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(buffer[:n], payload) {
			t.Fatal("outbound datagram boundary or payload changed")
		}

		if _, err := peer.WriteToUDP(buffer[:n], remote); err != nil {
			t.Fatal(err)
		}

		data, err := conn.Read()
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(data, payload) {
			t.Fatal("inbound datagram boundary or payload changed")
		}
	}
}

func TestUDPContractOversizedDatagram(t *testing.T) {
	conn, _ := newUDPContractFlow(t)

	if err := conn.Write(make([]byte, 65508)); err == nil {
		t.Fatal("oversized IPv4 datagram accepted")
	}

	if conn.Context().Err() != nil {
		t.Fatal("oversized datagram terminated the flow")
	}
}

func TestUDPContractIPv4Destination(t *testing.T) {
	transport, err := NewSimpleUDP(NewConfig())
	if err != nil {
		t.Fatal(err)
	}

	for _, destination := range []string{
		"[::1]:53",
		"[::]:53",
		"0.0.0.0:53",
		"127.0.0.1:0",
	} {
		t.Run(destination, func(t *testing.T) {
			conn, err := transport.ConnectUDP(
				context.Background(),
				netip.MustParseAddrPort(destination),
			)
			if err == nil {
				_ = conn.Close()
				t.Fatal("invalid destination accepted")
			}
		})
	}
}

func TestUDPContractCloseCancelsContext(t *testing.T) {
	conn, _ := newUDPContractFlow(t)

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-conn.Context().Done():
	default:
		t.Fatal("flow context was not cancelled")
	}

	if _, err := conn.Read(); err == nil {
		t.Fatal("read succeeded after close")
	}

	if err := conn.Write([]byte("closed")); err == nil {
		t.Fatal("write succeeded after close")
	}

	if err := conn.Close(); err != nil {
		t.Fatal("repeated close failed")
	}
}

func TestUDPContractConcurrentReadWrite(t *testing.T) {
	conn, peer := newUDPContractFlow(t)

	payload := []byte("concurrent datagram")

	type result struct {
		data []byte
		err  error
	}

	received := make(chan result, 1)
	written := make(chan error, 1)

	go func() {
		data, err := conn.Read()
		received <- result{data: data, err: err}
	}()

	go func() {
		written <- conn.Write(payload)
	}()

	buffer := make([]byte, 1024)

	n, remote, err := peer.ReadFromUDP(buffer)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := peer.WriteToUDP(buffer[:n], remote); err != nil {
		t.Fatal(err)
	}

	if err := <-written; err != nil {
		t.Fatal(err)
	}

	response := <-received
	if response.err != nil {
		t.Fatal(response.err)
	}

	if !bytes.Equal(response.data, payload) {
		t.Fatal("concurrent transfer payload mismatch")
	}
}
