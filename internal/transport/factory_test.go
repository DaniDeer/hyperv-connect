package transport_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/transport"
)

func TestExternalTransportCombinedRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	provider, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	tcpListener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpListener)

	destination := tcpListener.Addr().(*net.TCPAddr).
		AddrPort()

	udpServer, err := net.ListenUDP(
		"udp4",
		net.UDPAddrFromAddrPort(destination),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpServer)

	deadline, _ := ctx.Deadline()

	if err := tcpListener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := udpServer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	tcpPayload := []byte("native TCP round trip")

	udpPayloads := [][]byte{
		[]byte("first UDP datagram"),
		{},
		[]byte("second UDP datagram"),
	}

	tcpDone := make(chan error, 1)
	udpDone := make(chan error, 1)

	go func() {
		tcpDone <- func() error {
			conn, err := tcpListener.AcceptTCP()
			if err != nil {
				return err
			}
			defer testutil.CloseResource(t, conn)

			if err := conn.SetDeadline(deadline); err != nil {
				return err
			}

			// Read until the client half-closes.
			data, err := io.ReadAll(
				io.LimitReader(conn, 4096),
			)
			if err != nil {
				return err
			}

			if !bytes.Equal(data, tcpPayload) {
				return errors.New("incorrect TCP request")
			}

			n, err := conn.Write(data)
			if err != nil {
				return err
			}

			if n != len(data) {
				return io.ErrShortWrite
			}

			return conn.CloseWrite()
		}()
	}()

	go func() {
		udpDone <- func() error {
			buffer := make([]byte, 65535)

			for _, expected := range udpPayloads {
				n, peer, err :=
					udpServer.ReadFromUDPAddrPort(buffer)
				if err != nil {
					return err
				}

				if !bytes.Equal(buffer[:n], expected) {
					return errors.New("incorrect UDP datagram")
				}

				written, err :=
					udpServer.WriteToUDPAddrPort(
						buffer[:n],
						peer,
					)
				if err != nil {
					return err
				}

				if written != n {
					return io.ErrShortWrite
				}
			}

			return nil
		}()
	}()

	// Close the listeners and join the server workers even
	// when a client-side assertion fails.
	defer func() {
		_ = tcpListener.Close()
		_ = udpServer.Close()

		for _, done := range []chan error{
			tcpDone,
			udpDone,
		} {
			select {
			case err := <-done:
				if err != nil && !t.Failed() {
					t.Error(err)
				}

			case <-time.After(5 * time.Second):
				t.Error("native server worker did not terminate")
			}
		}
	}()

	tcpConn, err := provider.ConnectTCP(
		ctx,
		destination,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpConn)

	if err := tcpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	udpCtx, cancelUDP := context.WithCancel(ctx)
	defer cancelUDP()

	udpConn, err := provider.ConnectUDP(
		udpCtx,
		destination,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpConn)

	if udpConn.RemoteAddr() != destination {
		t.Fatal("incorrect native UDP destination")
	}

	n, err := tcpConn.Write(tcpPayload)
	if err != nil {
		t.Fatal(err)
	}

	if n != len(tcpPayload) {
		t.Fatal(io.ErrShortWrite)
	}

	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	// Exchange UDP datagrams while the TCP connection
	// remains open for its response.
	for _, expected := range udpPayloads {
		if err := udpConn.Write(expected); err != nil {
			t.Fatal(err)
		}

		actual, err := udpConn.Read()
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(actual, expected) {
			t.Fatal("UDP round trip changed datagram contents")
		}
	}

	// Cancelling UDP must not affect the TCP connection.
	cancelUDP()

	select {
	case <-udpConn.Context().Done():
	case <-ctx.Done():
		t.Fatal("UDP context did not terminate")
	}

	if _, err := udpConn.Read(); err == nil {
		t.Fatal("cancelled UDP connection remained readable")
	}

	response, err := io.ReadAll(
		io.LimitReader(tcpConn, 4096),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(response, tcpPayload) {
		t.Fatal("incorrect TCP response")
	}
}

func TestExternalTransportPreCancelled(t *testing.T) {
	provider, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	destination := netip.MustParseAddrPort(
		"127.0.0.1:12345",
	)

	tcpConn, err := provider.ConnectTCP(
		ctx,
		destination,
	)

	if tcpConn != nil {
		_ = tcpConn.Close()
		t.Fatal("cancelled TCP request opened a connection")
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected TCP error: %v", err)
	}

	udpConn, err := provider.ConnectUDP(
		ctx,
		destination,
	)

	if udpConn != nil {
		_ = udpConn.Close()
		t.Fatal("cancelled UDP request opened a connection")
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected UDP error: %v", err)
	}
}
