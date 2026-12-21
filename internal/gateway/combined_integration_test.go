package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestCombinedTCPUDPGatewayIntegration validates concurrent
// TCP and UDP forwarding through a shared IPv4 gateway.
func TestCombinedTCPUDPGatewayIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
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

			for {
				n, peer, err :=
					udpServer.ReadFromUDPAddrPort(buffer)
				if err != nil {
					if errors.Is(err, net.ErrClosed) {
						return nil
					}

					return err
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
		}()
	}()

	tcpJoined := false
	udpJoined := false

	defer func() {
		_ = tcpServer.Close()
		_ = udpServer.Close()

		join := func(done chan error, joined bool) {
			if joined {
				return
			}

			select {
			case err := <-done:
				if err != nil && !t.Failed() {
					t.Error(err)
				}

			case <-time.After(5 * time.Second):
				t.Error("native server worker did not terminate")
			}
		}

		join(tcpDone, tcpJoined)
		join(udpDone, udpJoined)
	}()

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	if err := configureGateway(hostStack); err != nil {
		t.Fatal(err)
	}

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	clientStack.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         1,
		},
	})

	var workers sync.WaitGroup

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, clientEndpoint, hostEndpoint)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, hostEndpoint, clientEndpoint)
	}()

	runtime := lifecycle.New(ctx)
	local := observability.NewLocal(nil)

	defer func() {
		runtime.Stop()
		cancel()
		workers.Wait()

		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cleanupCancel()

		if err := runtime.Wait(cleanupCtx); err != nil {
			t.Errorf("runtime cleanup failed: %v", err)
			return
		}

		if err := local.Shutdown(cleanupCtx); err != nil {
			t.Errorf("telemetry cleanup failed: %v", err)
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

	if !p.AllowsTCP(expected) ||
		!p.AllowsUDP(expected) {
		t.Fatal("combined test destination is not authorized")
	}

	denied := netip.MustParseAddrPort(
		"198.51.100.10:9444",
	)

	if p.AllowsTCP(denied) ||
		p.AllowsUDP(denied) {
		t.Fatal("unexpected authorization of adjacent port")
	}

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	nativeCombo, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	tcpProvider := &labTCPTransport{
		Direct:   direct,
		expected: expected,
		target:   target,
	}

	udpProvider := &labUDPTransport{
		Combo:    nativeCombo,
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

	observer, err := observability.NewFlowObserver(
		local.Telemetry(),
	)
	if err != nil {
		t.Fatal(err)
	}

	tcpLogger, err := newForwarderAuditLogger(
		local.Telemetry(),
		observability.ProtocolTCP,
	)
	if err != nil {
		t.Fatal(err)
	}

	udpLogger, err := newForwarderAuditLogger(
		local.Telemetry(),
		observability.ProtocolUDP,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := registerTCPHandler(
		hostStack,
		runtime,
		p,
		ForwardingExternalTest,
		provider,
		observer,
		tcpLogger,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	if err := registerUDPHandler(
		hostStack,
		runtime,
		p,
		ForwardingExternalTest,
		provider,
		observer,
		udpLogger,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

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

	udpA, err := gonet.DialUDP(
		clientStack,
		nil,
		&destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpA)

	udpB, err := gonet.DialUDP(
		clientStack,
		nil,
		&destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, udpB)

	if err := udpA.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := udpB.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if udpA.LocalAddr().String() ==
		udpB.LocalAddr().String() {
		t.Fatal("UDP flows share the same local endpoint")
	}

	tcpPayload := []byte("combined gateway TCP stream")

	udpPayloadA := [][]byte{
		{},
		[]byte("UDP flow A"),
	}

	udpPayloadB := [][]byte{
		[]byte("UDP flow B"),
		{0x00, 0xff, 0x42},
	}

	var tcpBytes int64
	var udpBytes int64
	var udpDatagrams int64

	exchangeTCP := func(payload []byte) {
		t.Helper()

		n, err := tcpConn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		response := make([]byte, len(payload))

		if _, err := io.ReadFull(
			tcpConn,
			response,
		); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(response, payload) {
			t.Fatal("TCP payload mismatch")
		}

		tcpBytes += int64(len(payload))
	}

	exchangeUDP := func(
		conn *gonet.UDPConn,
		payload []byte,
	) {
		t.Helper()

		n, err := conn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		buffer := make([]byte, 65535)

		n, err = conn.Read(buffer)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(buffer[:n], payload) {
			t.Fatal("UDP payload mismatch")
		}

		udpBytes += int64(len(payload))
		udpDatagrams++
	}

	// Establish TCP first, then admit two independent UDP
	// flows while keeping the TCP stream open.
	exchangeTCP(tcpPayload)

	exchangeUDP(udpA, udpPayloadA[0])
	exchangeUDP(udpB, udpPayloadB[0])

	exchangeTCP(tcpPayload)

	exchangeUDP(udpA, udpPayloadA[1])
	exchangeUDP(udpB, udpPayloadB[1])

	exchangeTCP(tcpPayload)

	if tcpProvider.attempts.Load() != 1 {
		t.Fatal("unexpected native TCP connection count")
	}

	if udpProvider.attempts.Load() != 2 {
		t.Fatal("unexpected native UDP connection count")
	}

	if runtime.Active() != 3 {
		t.Fatalf(
			"expected three active handlers, got %d",
			runtime.Active(),
		)
	}

	// Complete TCP gracefully while both UDP flows remain
	// active.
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

	// Observe TCP handler completion before cancelling UDP.
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for runtime.Active() != 2 {
		select {
		case <-ctx.Done():
			t.Fatal("TCP flow did not complete independently")

		case <-ticker.C:
		}
	}

	exchangeUDP(udpA, []byte("UDP after TCP completion"))

	runtime.Stop()

	waitCtx, waitCancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer waitCancel()

	if err := runtime.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	if runtime.Active() != 0 {
		t.Fatal("runtime handlers remained active")
	}

	if err := udpServer.Close(); err != nil {
		t.Fatal(err)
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

	data, err := local.Collect(ctx)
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

	expectedMetrics := map[string]int64{
		"tcp/flow.requests":          1,
		"tcp/flow.active":            0,
		"tcp/flow.completed/success": 1,
		"tcp/flow.bytes/outbound":    tcpBytes,
		"tcp/flow.bytes/inbound":     tcpBytes,

		"udp/flow.requests":            2,
		"udp/flow.active":              0,
		"udp/flow.completed/cancelled": 2,
		"udp/flow.bytes/outbound":      udpBytes,
		"udp/flow.bytes/inbound":       udpBytes,
		"udp/flow.datagrams/outbound":  udpDatagrams,
		"udp/flow.datagrams/inbound":   udpDatagrams,
	}

	expectedHistograms := map[string]uint64{
		"tcp/flow.duration":                      1,
		"tcp/transport.connect.duration/success": 1,
		"udp/flow.duration":                      2,
		"udp/transport.connect.duration/success": 2,
	}

	seen := make(map[string]bool)
	histograms := make(map[string]bool)

	for _, point := range snapshot.Metrics {
		const prefix = "hyperv_connect."

		key := point.Attributes["protocol"] +
			"/" + point.Name[len(prefix):]

		switch point.Name {
		case "hyperv_connect.flow.completed",
			"hyperv_connect.transport.connect.duration":
			key += "/" + point.Attributes["outcome"]

		case "hyperv_connect.flow.bytes",
			"hyperv_connect.flow.datagrams":
			key += "/" + point.Attributes["direction"]
		}

		if point.Histogram != nil {
			want, known := expectedHistograms[key]

			if !known ||
				histograms[key] ||
				point.Histogram.Count != want {
				t.Fatalf("incorrect histogram: %s", key)
			}

			histograms[key] = true
			continue
		}

		want, known := expectedMetrics[key]

		if !known || seen[key] {
			t.Fatalf("unexpected metric series: %s", key)
		}

		if point.Value == nil {
			t.Fatalf("missing metric value: %s", key)
		}

		if *point.Value != want {
			t.Fatalf(
				"metric %s: got %d, want %d",
				key,
				*point.Value,
				want,
			)
		}

		seen[key] = true
	}

	if len(seen) != len(expectedMetrics) {
		t.Fatal("incomplete protocol-specific metric accounting")
	}

	if len(histograms) != len(expectedHistograms) {
		t.Fatal("incomplete protocol-specific histogram accounting")
	}
}
