package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestGuestUDPEndpointStackIntegration validates the guest
// datagram adapter against actual gVisor UDP sockets.
func TestGuestUDPEndpointStackIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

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

	defer func() {
		cancel()
		workers.Wait()
	}()

	hostAddress := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 1}),
		Port: 9443,
	}

	clientAddress := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 2}),
		Port: 9444,
	}

	hostConn, err := gonet.DialUDP(
		hostStack,
		&hostAddress,
		&clientAddress,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, hostConn)

	clientConn, err := gonet.DialUDP(
		clientStack,
		&clientAddress,
		&hostAddress,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, clientConn)

	deadline, _ := ctx.Deadline()

	if err := hostConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := clientConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	hostCtx, cancelHost := context.WithCancel(ctx)
	defer cancelHost()

	guest, err := newGuestUDPEndpoint(
		hostCtx,
		hostConn,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, guest)

	if guest.LocalAddr() != netip.MustParseAddrPort(
		"192.0.2.1:9443",
	) {
		t.Fatal("incorrect guest endpoint local address")
	}

	if guest.RemoteAddr() != netip.MustParseAddrPort(
		"192.0.2.2:9444",
	) {
		t.Fatal("incorrect guest endpoint remote address")
	}

	payloads := [][]byte{
		[]byte("first UDP datagram"),
		{},
		[]byte("second UDP datagram"),
		bytes.Repeat([]byte{0xab}, 1024),
		{0x00, 0xff, 0x01},
	}

	buffer := make([]byte, 65535)

	for i, payload := range payloads {
		n, err := clientConn.Write(payload)
		if err != nil {
			t.Fatalf("datagram %d client write: %v", i, err)
		}

		if n != len(payload) {
			t.Fatal("partial client UDP write")
		}

		actual, err := guest.Read()
		if err != nil {
			t.Fatalf("datagram %d guest read: %v", i, err)
		}

		if !bytes.Equal(actual, payload) {
			t.Fatalf("datagram %d guest payload mismatch", i)
		}

		if err := guest.Write(payload); err != nil {
			t.Fatalf("datagram %d guest write: %v", i, err)
		}

		n, err = clientConn.Read(buffer)
		if err != nil {
			t.Fatalf("datagram %d client read: %v", i, err)
		}

		if !bytes.Equal(buffer[:n], payload) {
			t.Fatalf("datagram %d client payload mismatch", i)
		}
	}

	if err := guest.Write(
		make([]byte, maxIPv4UDPPayload+1),
	); err == nil {
		t.Fatal("oversized guest datagram accepted")
	}

	// Cancellation must interrupt an outstanding read.
	readStarted := make(chan struct{})
	readDone := make(chan error, 1)

	go func() {
		close(readStarted)

		_, err := guest.Read()
		readDone <- err
	}()

	<-readStarted

	cancelHost()

	select {
	case err := <-readDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected cancelled read result: %v", err)
		}

	case <-time.After(time.Second):
		t.Fatal("guest UDP read did not terminate after cancellation")
	}

	if err := guest.Write([]byte("cancelled")); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("unexpected cancelled write result: %v", err)
	}

	if err := guest.Close(); err != nil {
		t.Fatal(err)
	}

	if err := guest.Close(); err != nil {
		t.Fatal("repeated guest endpoint close failed")
	}
}

// TestExternalUDPForwarderIntegration exercises the complete
// UDP forwarding path using two gVisor IPv4 stacks and a
// native loopback UDP server.
func TestExternalUDPForwarderIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	server, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	deadline, _ := ctx.Deadline()

	if err := server.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	payloads := [][]byte{
		[]byte("first forwarded UDP datagram"),
		{},
		[]byte("second forwarded UDP datagram"),
		bytes.Repeat([]byte{0xab}, 1024),
		{0x00, 0xff, 0x01},
	}

	var expectedBytes int64

	for _, payload := range payloads {
		expectedBytes += int64(len(payload))
	}

	serverDone := make(chan error, 1)

	go func() {
		serverDone <- func() error {
			buffer := make([]byte, 65535)

			for i, expected := range payloads {
				n, peer, err :=
					server.ReadFromUDPAddrPort(buffer)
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
					server.WriteToUDPAddrPort(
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

	serverJoined := false

	defer func() {
		_ = server.Close()

		if serverJoined {
			return
		}

		select {
		case err := <-serverDone:
			if err != nil && !t.Failed() {
				t.Error(err)
			}

		case <-time.After(5 * time.Second):
			t.Error("native UDP server did not terminate")
		}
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

	local := observability.NewLocal(
		newFlowLoggingFixture(
			t,
			"udp",
			"authorized external test",
		),
	)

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

	denied := netip.MustParseAddrPort(
		"198.51.100.10:9444",
	)

	p, err := (config.NetworkConfig{
		TCP: config.ProtocolConfig{
			Default: "deny",
		},
		UDP: config.ProtocolConfig{
			Default: "deny",
			Rules: []config.RuleConfig{
				{
					Action:      "allow",
					Destination: expected.Addr().String(),
					Ports:       []string{"9443"},
				},
			},
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	if !p.AllowsUDP(expected) ||
		p.AllowsUDP(denied) ||
		p.AllowsTCP(expected) {
		t.Fatal("incorrect test network policy")
	}

	combo, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	provider := &labUDPTransport{
		Combo:    combo,
		expected: expected,
		target: server.LocalAddr().(*net.UDPAddr).
			AddrPort(),
	}

	observer, err := observability.NewFlowObserver(
		local.Telemetry(),
	)
	if err != nil {
		t.Fatal(err)
	}

	logger, err := newForwarderAuditLogger(
		local.Telemetry(),
		observability.ProtocolUDP,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := registerUDPHandler(
		hostStack,
		runtime,
		p,
		ForwardingExternalTest,
		provider,
		observer,
		logger,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	destination := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4(expected.Addr().As4()),
		Port: expected.Port(),
	}

	conn, err := gonet.DialUDP(
		clientStack,
		nil,
		&destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	buffer := make([]byte, 65535)

	// The first datagram must survive forwarder admission
	// and endpoint creation without retransmission.
	for i, payload := range payloads {
		n, err := conn.Write(payload)
		if err != nil {
			t.Fatalf("UDP datagram %d write: %v", i, err)
		}

		if n != len(payload) {
			t.Fatal("partial UDP datagram write")
		}

		n, err = conn.Read(buffer)
		if err != nil {
			t.Fatalf("UDP datagram %d read: %v", i, err)
		}

		if !bytes.Equal(buffer[:n], payload) {
			t.Fatalf("UDP datagram %d round trip mismatch", i)
		}
	}

	select {
	case err := <-serverDone:
		serverJoined = true

		if err != nil {
			t.Fatal(err)
		}

	case <-ctx.Done():
		t.Fatal("native UDP exchange did not complete")
	}

	if provider.attempts.Load() != 1 {
		t.Fatal("expected exactly one native UDP flow")
	}

	// Send a datagram to an unauthorized destination.
	// UDP writes can succeed locally even if the gateway
	// subsequently rejects the datagram.
	deniedDestination := destination
	deniedDestination.Port = denied.Port()

	deniedConn, err := gonet.DialUDP(
		clientStack,
		nil,
		&deniedDestination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, deniedConn)

	if err := deniedConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if _, err := deniedConn.Write(
		[]byte("denied UDP datagram"),
	); err != nil {
		t.Fatal(err)
	}

	collect := func() observability.DiagnosticSnapshot {
		t.Helper()

		data, err := local.Collect(ctx)
		if err != nil {
			t.Fatal(err)
		}

		snapshot, err :=
			observability.BuildDiagnosticSnapshot(
				data,
				time.Now(),
			)
		if err != nil {
			t.Fatal(err)
		}

		return snapshot
	}

	// Wait for the actual policy rejection metric rather
	// than relying on an arbitrary socket timeout.
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

waitForRejection:
	for {
		for _, point := range collect().Metrics {
			if point.Name == "hyperv_connect.flow.rejections" &&
				point.Attributes["protocol"] == "udp" &&
				point.Attributes["reason"] == "policy" &&
				point.Value != nil &&
				*point.Value == 1 {
				break waitForRejection
			}
		}

		select {
		case <-ctx.Done():
			t.Fatal("UDP policy rejection was not observed")

		case <-ticker.C:
		}
	}

	if provider.attempts.Load() != 1 {
		t.Fatal("rejected UDP flow reached native transport")
	}

	// The admitted flow must remain active until cancellation.
	if runtime.Active() != 1 {
		t.Fatalf(
			"unexpected active UDP handlers: %d",
			runtime.Active(),
		)
	}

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
		t.Fatal("UDP handlers remained active after shutdown")
	}

	// Final accounting is collected after all flow workers
	// have released their runtime admission.
	snapshot := collect()

	expectedMetrics := map[string]int64{
		"flow.requests":            2,
		"flow.rejections/policy":   1,
		"flow.active":              0,
		"flow.completed/cancelled": 1,
		"flow.bytes/outbound":      expectedBytes,
		"flow.bytes/inbound":       expectedBytes,
		"flow.datagrams/outbound":  int64(len(payloads)),
		"flow.datagrams/inbound":   int64(len(payloads)),
	}

	seen := make(map[string]bool)

	var durationFound bool
	var connectionFound bool

	for _, point := range snapshot.Metrics {
		if point.Attributes["protocol"] != "udp" {
			continue
		}

		const prefix = "hyperv_connect."
		key := point.Name[len(prefix):]

		switch point.Name {
		case "hyperv_connect.flow.rejections":
			key += "/" + point.Attributes["reason"]

		case "hyperv_connect.flow.completed":
			key += "/" + point.Attributes["outcome"]

		case "hyperv_connect.flow.bytes",
			"hyperv_connect.flow.datagrams":
			key += "/" + point.Attributes["direction"]

		case "hyperv_connect.flow.duration":
			if point.Histogram == nil ||
				point.Histogram.Count != 1 {
				t.Fatal("incorrect UDP flow duration")
			}

			durationFound = true
			continue

		case "hyperv_connect.transport.connect.duration":
			if point.Histogram == nil ||
				point.Histogram.Count != 1 ||
				point.Attributes["outcome"] != "success" {
				t.Fatal("incorrect UDP connection metric")
			}

			connectionFound = true
			continue
		}

		want, known := expectedMetrics[key]
		if !known {
			t.Fatalf("unexpected UDP metric series: %s", key)
		}

		if seen[key] {
			t.Fatalf("duplicate UDP metric series: %s", key)
		}

		if point.Value == nil || *point.Value != want {
			t.Fatalf(
				"incorrect UDP metric: %s, expected %d",
				key,
				want,
			)
		}

		seen[key] = true
	}

	if len(seen) != len(expectedMetrics) {
		t.Fatalf(
			"incomplete UDP accounting: got %d, want %d",
			len(seen),
			len(expectedMetrics),
		)
	}

	if !durationFound || !connectionFound {
		t.Fatal("missing UDP histogram metrics")
	}

	if provider.attempts.Load() != 1 {
		t.Fatal("unexpected additional native UDP connection")
	}
}
