package gateway

import (
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestUDPForwarderCapacityRecovery(t *testing.T) {
	const idleTimeout = 2 * time.Second

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	destination := netip.MustParseAddrPort(
		"198.51.100.10:9443",
	)

	p, err := policy.NewWithTCPAndUDP(
		destination.String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	var serverWorkers sync.WaitGroup

	serverWorkers.Add(1)

	go func() {
		defer serverWorkers.Done()

		buffer := make([]byte, 65535)

		for {
			n, peer, err := listener.ReadFromUDP(buffer)
			if err != nil {
				return
			}

			if _, err := listener.WriteToUDP(
				buffer[:n],
				peer,
			); err != nil {
				return
			}
		}
	}()

	defer func() {
		_ = listener.Close()
		serverWorkers.Wait()
	}()

	native, err := transport.NewExternalTransport()
	if err != nil {
		t.Fatal(err)
	}

	provider := &labUDPTransport{
		Combo:    native,
		expected: destination,
		target:   listener.LocalAddr().(*net.UDPAddr).AddrPort(),
	}

	hostStack, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	clientStack, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	if err := configureGateway(hostStack); err != nil {
		t.Fatal(err)
	}

	clientStack.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         1,
		},
	})

	r := &Runtime{
		lifecycle: lifecycle.New(ctx),
	}

	r.telemetry = observability.NewLocal(
		testutil.NewEnabledDiscardLogger(),
	)

	tcpListener, err := net.Listen(
		"tcp4",
		"127.0.0.1:0",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpListener)

	tcpServerCtx, stopTCPServer := context.WithCancel(ctx)

	var tcpServerWorkers sync.WaitGroup
	tcpServerWorkers.Add(1)

	go func() {
		defer tcpServerWorkers.Done()

		conn, err := tcpListener.Accept()
		if err != nil {
			return
		}
		defer testutil.CloseResource(t, conn)

		stop := context.AfterFunc(
			tcpServerCtx,
			func() { _ = conn.Close() },
		)
		defer stop()

		_, _ = io.Copy(conn, conn)
	}()

	defer func() {
		stopTCPServer()
		_ = tcpListener.Close()
		tcpServerWorkers.Wait()
	}()

	direct, err := transport.NewDirect(
		transport.NewConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}

	tcpProvider := &labTCPTransport{
		Direct:   direct,
		expected: destination,
		target:   tcpListener.Addr().(*net.TCPAddr).AddrPort(),
	}

	combined, err := transport.NewCombo(
		tcpProvider,
		provider,
	)
	if err != nil {
		t.Fatal(err)
	}

	var workers sync.WaitGroup

	defer func() {
		r.lifecycle.Stop()
		cancel()
		workers.Wait()

		waitCtx, waitCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer waitCancel()

		if err := r.lifecycle.Wait(waitCtx); err != nil {
			t.Errorf("handler drain: %v", err)
			return
		}

		if err := r.shutdownObservability(); err != nil {
			t.Errorf("observability shutdown: %v", err)
		}
	}()

	if err := r.initializeObservability(); err != nil {
		t.Fatal(err)
	}

	if err := registerTCPHandler(
		hostStack,
		r.lifecycle,
		p,
		ForwardingExternalTest,
		combined,
		r.flowObserver,
		r.tcpAudit,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	if err := registerUDPHandlerWithIdleTimeout(
		hostStack,
		r.lifecycle,
		p,
		ForwardingExternalTest,
		combined,
		r.flowObserver,
		r.udpAudit,
		idleTimeout,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	workers.Add(2)

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, clientEndpoint, hostEndpoint)
	}()

	go func() {
		defer workers.Done()
		transferTestPackets(ctx, hostEndpoint, clientEndpoint)
	}()

	address := tcpip.FullAddress{
		NIC: 1,
		Addr: tcpip.AddrFrom4(
			destination.Addr().As4(),
		),
		Port: destination.Port(),
	}

	tcpConn, err := gonet.DialContextTCP(
		ctx,
		clientStack,
		address,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, tcpConn)

	deadline, _ := ctx.Deadline()

	if err := tcpConn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	verifyTCP := func() {
		t.Helper()

		payload := []byte("TCP remains operational")

		n, err := tcpConn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		reply := make([]byte, len(payload))

		if _, err := io.ReadFull(tcpConn, reply); err != nil {
			t.Fatal(err)
		}

		if string(reply) != string(payload) {
			t.Fatal("TCP payload mismatch")
		}

		if tcpProvider.attempts.Load() != 1 {
			t.Fatal("TCP connection was recreated")
		}
	}

	var connections []*gonet.UDPConn

	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()

	openUDP := func() *gonet.UDPConn {
		t.Helper()

		conn, err := gonet.DialUDP(
			clientStack,
			nil,
			&address,
			ipv4.ProtocolNumber,
		)
		if err != nil {
			t.Fatal(err)
		}

		connections = append(connections, conn)

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		return conn
	}

	verifyUDP := func(conn *gonet.UDPConn) {
		t.Helper()

		payload := []byte("UDP capacity recovery")

		n, err := conn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		reply := make([]byte, 4096)

		n, err = conn.Read(reply)
		if err != nil {
			t.Fatal(err)
		}

		if string(reply[:n]) != string(payload) {
			t.Fatal("UDP payload mismatch")
		}
	}

	metric := func(
		name, protocol, attribute, value string,
	) int64 {
		return capacityMetric(
			t, ctx, r,
			"hyperv_connect.flow."+name,
			protocol,
			attribute,
			value,
		)
	}

	assertActive := func(tcpActive, udpActive int) {
		t.Helper()

		waitForCapacityCondition(
			t, ctx,
			"expected recovery flow counts",
			func() bool {
				return r.lifecycle.Active() ==
					tcpActive+udpActive &&
					metric("active", "tcp", "", "") ==
						int64(tcpActive) &&
					metric("active", "udp", "", "") ==
						int64(udpActive)
			},
		)
	}

	verifyTCP()
	assertActive(1, 0)

	// Exhaust the production UDP capacity.
	for i := 0; i < config.DefaultUDPMaxActiveFlows; i++ {
		verifyUDP(openUDP())
	}

	assertActive(1, config.DefaultUDPMaxActiveFlows)

	if provider.attempts.Load() != uint64(config.DefaultUDPMaxActiveFlows) {
		t.Fatal("incorrect initial UDP transport attempts")
	}

	t.Logf(
		"PASS: Initial UDP capacity exhausted: %d",
		config.DefaultUDPMaxActiveFlows,
	)

	rejected := openUDP()

	if _, err := rejected.Write(
		[]byte("capacity rejection probe"),
	); err != nil {
		t.Fatal(err)
	}

	waitForCapacityCondition(
		t, ctx,
		"UDP capacity rejection",
		func() bool {
			return metric(
				"rejections", "udp", "reason", "capacity",
			) == 1
		},
	)

	_ = rejected.Close()

	assertActive(1, config.DefaultUDPMaxActiveFlows)

	if provider.attempts.Load() != uint64(config.DefaultUDPMaxActiveFlows) {
		t.Fatal("rejected UDP flow reached native transport")
	}

	t.Log("PASS: UDP saturation enforced")

	verifyTCP()

	// No UDP activity: allow every admitted flow to expire.
	waitForCapacityCondition(
		t, ctx,
		"all UDP sessions expired",
		func() bool {
			return r.lifecycle.Active() == 1 &&
				metric("active", "udp", "", "") == 0 &&
				metric(
					"completed", "udp",
					"outcome", "idle_timeout",
				) == int64(config.DefaultUDPMaxActiveFlows)
		},
	)

	assertActive(1, 0)
	verifyTCP()

	t.Log("PASS: All UDP sessions expired")
	t.Log("PASS: TCP survives UDP idle expiration")

	// Reuse the original guest UDP endpoints and tuples.
	// Each must establish a new host-side forwarding flow.
	for i := 0; i < config.DefaultUDPMaxActiveFlows; i++ {
		verifyUDP(connections[i])
	}

	assertActive(1, config.DefaultUDPMaxActiveFlows)

	if provider.attempts.Load() != uint64(2*config.DefaultUDPMaxActiveFlows) {
		t.Fatal("incorrect recovered UDP transport attempts")
	}

	if metric("requests", "udp", "", "") !=
		int64(2*config.DefaultUDPMaxActiveFlows+1) {
		t.Fatal("incorrect UDP request accounting")
	}

	verifyTCP()

	t.Logf(
		"PASS: All %d UDP session slots recovered",
		config.DefaultUDPMaxActiveFlows,
	)
	t.Log("PASS: Original UDP tuples successfully reused")
	t.Log("PASS: TCP connection remains unchanged")

	r.lifecycle.Stop()

	waitCtx, waitCancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer waitCancel()

	if err := r.lifecycle.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	assertActive(0, 0)

	if metric(
		"completed", "udp", "outcome", "idle_timeout",
	) != int64(config.DefaultUDPMaxActiveFlows) {
		t.Fatal("incorrect UDP idle completion count")
	}

	if metric(
		"completed", "udp", "outcome", "cancelled",
	) != int64(config.DefaultUDPMaxActiveFlows) {
		t.Fatal("incorrect UDP cancellation count")
	}

	if metric("completed", "udp", "", "") !=
		int64(2*config.DefaultUDPMaxActiveFlows) {
		t.Fatal("incorrect total UDP completion count")
	}

	if metric(
		"completed", "tcp", "outcome", "cancelled",
	) != 1 {
		t.Fatal("incorrect TCP cancellation count")
	}

	if metric("completed", "tcp", "", "") != 1 {
		t.Fatal("incorrect total TCP completion count")
	}

	if tcpProvider.attempts.Load() != 1 {
		t.Fatal("unexpected TCP transport recreation")
	}

	if provider.attempts.Load() != uint64(2*config.DefaultUDPMaxActiveFlows) {
		t.Fatal("unexpected final UDP transport attempts")
	}

	t.Log("PASS: Complete recovered session drain")
	t.Log("PASS: Consistent lifecycle metrics")
}
