package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestHyperKitEthernetFrameTransport(t *testing.T) {
	guest, host := net.Pipe()
	defer testutil.CloseResource(t, guest)
	defer testutil.CloseResource(t, host)

	deadline := time.Now().Add(5 * time.Second)

	if err := guest.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := host.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	frame := make([]byte, 64)

	header.Ethernet(frame).Encode(
		&header.EthernetFields{
			SrcAddr: "\x02\x00\x00\x00\x00\x01",
			DstAddr: "\x5a\x94\xef\xe4\x0c\xdd",
			Type:    header.IPv4ProtocolNumber,
		},
	)

	for i := header.EthernetMinimumSize; i < len(frame); i++ {
		frame[i] = byte(i)
	}

	writeDone := make(chan error, 1)

	go func() {
		writeDone <- writeTestEthernetFrame(guest, frame)
	}()

	received, err := readTestEthernetFrame(host)
	if err != nil {
		t.Fatal(err)
	}

	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}

	if string(received) != string(frame) {
		t.Fatal("Ethernet frame mismatch")
	}
}

func TestEthernetGatewayIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	listener, err := net.Listen(
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	serverDone := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer testutil.CloseResource(t, conn)

		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			serverDone <- err
			return
		}

		_, err = io.Copy(conn, conn)
		serverDone <- err
	}()

	expected := netip.MustParseAddrPort(
		"198.51.100.10:9443",
	)

	p, err := policy.New(expected.String())
	if err != nil {
		t.Fatal(err)
	}

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	provider := &labTCPTransport{
		Direct:   direct,
		expected: expected,
		target: netip.MustParseAddrPort(
			listener.Addr().String(),
		),
	}

	guest, host := net.Pipe()

	var workers sync.WaitGroup

	r, initErr := NewRuntime(
		ctx,
		p,
		ForwardingExternalTest,
		provider,
		config.TelemetrySettings{},
		slog.New(slog.DiscardHandler),
		config.ResourceSettings{},
	)

	defer func() {
		cancel()

		testutil.CloseResource(t, guest)
		testutil.CloseResource(t, host)

		workers.Wait()

		if r != nil {
			if err := r.Shutdown(host); err != nil {
				t.Errorf("runtime shutdown: %v", err)
			}

			if active := r.lifecycle.Active(); active != 0 {
				t.Errorf(
					"remaining active handlers: %d",
					active,
				)
			}
		}
	}()

	if initErr != nil {
		t.Fatal(initErr)
	}

	deadline, _ := ctx.Deadline()

	if err := guest.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := host.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	clientStack, clientEndpoint := newTestEthernetClient(t)

	workers.Add(3)

	go func() {
		defer workers.Done()

		err := r.networkSwitch.Accept(
			ctx,
			host,
			types.HyperKitProtocol,
		)

		if err != nil && ctx.Err() == nil {
			t.Errorf("switch transport: %v", err)
		}
	}()

	go func() {
		defer workers.Done()

		err := sendTestEthernetPackets(
			ctx,
			clientEndpoint,
			guest,
		)

		if err != nil && ctx.Err() == nil {
			t.Errorf("guest transmit: %v", err)
		}
	}()

	go func() {
		defer workers.Done()

		err := receiveTestEthernetPackets(
			ctx,
			guest,
			clientEndpoint,
		)

		if err != nil && ctx.Err() == nil {
			t.Errorf("guest receive: %v", err)
		}
	}()

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4(expected.Addr().As4()),
		Port: expected.Port(),
	}

	t.Log("Connecting through Ethernet gateway")

	conn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatalf("gateway TCP connection failed: %v", err)
	}
	defer testutil.CloseResource(t, conn)

	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	payload := []byte(
		"hyperv-connect-ethernet-gateway-integration",
	)

	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}

	response := make([]byte, len(payload))

	if _, err := io.ReadFull(conn, response); err != nil {
		t.Fatal(err)
	}

	if string(response) != string(payload) {
		t.Fatalf("payload mismatch: %q", response)
	}

	t.Logf(
		"Ethernet gateway payload verified: %d bytes",
		len(payload),
	)

	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	remaining, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining) != 0 {
		t.Fatalf("unexpected trailing data: %q", remaining)
	}

	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("native TCP server did not terminate")
	}

	// Verify rejection of an unauthorized destination port.
	destination.Port = 9444

	deniedConn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)

	if err == nil {
		testutil.CloseResource(t, deniedConn)
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection timed out")
	}

	t.Log("Ethernet gateway policy rejection verified")
}

// TestCombinedEthernetRuntimeIntegration exercises TCP and
// UDP through the production runtime connection entrypoint,
// including HTTP CONNECT setup, HyperKit framing and ARP.
func TestCombinedEthernetRuntimeIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	deadline, _ := ctx.Deadline()

	tcpServer, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpServer)

	target := tcpServer.Addr().(*net.TCPAddr).
		AddrPort()

	udpServer, err := net.ListenUDP(
		"udp4",
		net.UDPAddrFromAddrPort(target),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpServer)

	if err := tcpServer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := udpServer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	tcpDone := make(chan error, 1)
	udpDone := make(chan error, 1)

	udpPayloads := [][]byte{
		{},
		[]byte("Ethernet UDP datagram"),
		bytes.Repeat([]byte{0xab}, 1024),
		{0x00, 0xff, 0x42},
	}

	go func() {
		tcpDone <- func() error {
			conn, err := tcpServer.AcceptTCP()
			if err != nil {
				return err
			}
			defer testutil.CloseResource(t, conn)

			if err := conn.SetDeadline(deadline); err != nil {
				return err
			}

			_, err = io.Copy(conn, conn)
			return err
		}()
	}()

	go func() {
		udpDone <- func() error {
			buffer := make([]byte, 65535)

			for i, expected := range udpPayloads {
				n, peer, err :=
					udpServer.ReadFromUDPAddrPort(buffer)
				if err != nil {
					return err
				}

				if !bytes.Equal(buffer[:n], expected) {
					return fmt.Errorf(
						"native UDP datagram %d mismatch",
						i,
					)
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

	tcpJoined := false
	udpJoined := false

	defer func() {
		_ = tcpServer.Close()
		_ = udpServer.Close()

		for _, server := range []struct {
			done   chan error
			joined bool
		}{
			{tcpDone, tcpJoined},
			{udpDone, udpJoined},
		} {
			if server.joined {
				continue
			}

			select {
			case err := <-server.done:
				if err != nil && !t.Failed() {
					t.Error(err)
				}

			case <-time.After(5 * time.Second):
				t.Error("native server worker did not terminate")
			}
		}
	}()

	expected := netip.MustParseAddrPort(
		"198.51.100.10:9443",
	)

	p, err := policy.NewWithTCPAndUDP(
		expected.String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	combo, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	tcpProvider := &labTCPTransport{
		Direct:   direct,
		expected: expected,
		target:   target,
	}

	udpProvider := &labUDPTransport{
		Combo:    combo,
		expected: expected,
		target:   target,
	}

	provider, err := transport.NewCombo(
		tcpProvider,
		udpProvider,
	)
	if err != nil {
		t.Fatal(err)
	}

	fixture := newTestRuntimeFixtureWithContext(
		t, ctx, cancel, p, provider,
	)

	r := fixture.runtime
	clientStack := fixture.startEthernetClient(t)

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4(expected.Addr().As4()),
		Port: expected.Port(),
	}

	tcpConn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpConn)

	if err := tcpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	udpConn, err := gonet.DialUDP(
		clientStack,
		nil,
		&destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpConn)

	if err := udpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	tcpPayload := []byte(
		"combined Ethernet runtime TCP stream",
	)

	exchangeTCP := func() {
		t.Helper()

		n, err := tcpConn.Write(tcpPayload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(tcpPayload) {
			t.Fatal(io.ErrShortWrite)
		}

		response := make([]byte, len(tcpPayload))

		if _, err := io.ReadFull(
			tcpConn,
			response,
		); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(response, tcpPayload) {
			t.Fatal("Ethernet TCP payload mismatch")
		}
	}

	exchangeTCP()

	buffer := make([]byte, 65535)

	var udpBytes int64

	for i, payload := range udpPayloads {
		n, err := udpConn.Write(payload)
		if err != nil {
			t.Fatalf("UDP datagram %d write: %v", i, err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		n, err = udpConn.Read(buffer)
		if err != nil {
			t.Fatalf("UDP datagram %d read: %v", i, err)
		}

		if !bytes.Equal(buffer[:n], payload) {
			t.Fatalf("Ethernet UDP datagram %d mismatch", i)
		}

		udpBytes += int64(len(payload))
	}

	exchangeTCP()

	if tcpProvider.attempts.Load() != 1 {
		t.Fatal("unexpected native TCP connection count")
	}

	if udpProvider.attempts.Load() != 1 {
		t.Fatal("unexpected native UDP connection count")
	}

	if r.lifecycle.Active() != 2 {
		t.Fatalf(
			"expected two active handlers, got %d",
			r.lifecycle.Active(),
		)
	}

	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	remaining, err := io.ReadAll(tcpConn)
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining) != 0 {
		t.Fatal("unexpected trailing TCP data")
	}

	select {
	case err := <-tcpDone:
		tcpJoined = true

		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("native TCP server did not terminate")
	}

	select {
	case err := <-udpDone:
		udpJoined = true

		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("native UDP server did not terminate")
	}

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for r.lifecycle.Active() != 1 {
		select {
		case <-ctx.Done():
			t.Fatal("TCP handler did not complete")

		case <-ticker.C:
		}
	}

	// Stop admission and drain the remaining UDP flow.
	// Keep the telemetry provider available for inspection.
	fixture.quiesce()

	waitCtx, waitCancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer waitCancel()

	if err := r.lifecycle.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("runtime handlers remained active")
	}

	data, err := r.telemetry.Collect(waitCtx)
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := observability.BuildDiagnosticSnapshot(
		data,
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	tcpBytes := int64(2 * len(tcpPayload))

	expectedMetrics := map[string]int64{
		"tcp/flow.requests":            1,
		"tcp/flow.active":              0,
		"tcp/flow.completed/success":   1,
		"tcp/flow.bytes/outbound":      tcpBytes,
		"tcp/flow.bytes/inbound":       tcpBytes,
		"udp/flow.requests":            1,
		"udp/flow.active":              0,
		"udp/flow.completed/cancelled": 1,
		"udp/flow.bytes/outbound":      udpBytes,
		"udp/flow.bytes/inbound":       udpBytes,
		"udp/flow.datagrams/outbound":  int64(len(udpPayloads)),
		"udp/flow.datagrams/inbound":   int64(len(udpPayloads)),
	}

	seen := make(map[string]bool)

	for _, point := range snapshot.Metrics {
		if point.Histogram != nil ||
			point.Name == "hyperv_connect.audit.suppressed" {
			continue
		}

		const prefix = "hyperv_connect."

		key := point.Attributes["protocol"] +
			"/" + point.Name[len(prefix):]

		switch point.Name {
		case "hyperv_connect.flow.completed":
			key += "/" + point.Attributes["outcome"]

		case "hyperv_connect.flow.bytes",
			"hyperv_connect.flow.datagrams":
			key += "/" + point.Attributes["direction"]
		}

		want, known := expectedMetrics[key]

		if !known || seen[key] {
			t.Fatalf("unexpected metric series: %s", key)
		}

		if point.Value == nil || *point.Value != want {
			t.Fatalf("incorrect metric value: %s", key)
		}

		seen[key] = true
	}

	if len(seen) != len(expectedMetrics) {
		t.Fatal("incomplete Ethernet runtime metrics")
	}

	t.Log("PASS: Production runtime handshake")
	t.Log("PASS: Combined Ethernet TCP/UDP forwarding")
	t.Log("PASS: Empty first UDP datagram")
	t.Log("PASS: Independent native transport delegation")
	t.Log("PASS: Runtime-owned telemetry accounting")
	t.Log("PASS: Complete handler drain")
}
