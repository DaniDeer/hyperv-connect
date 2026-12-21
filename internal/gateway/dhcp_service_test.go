package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/insomniacslk/dhcp/dhcpv4"
)

func newDHCPServiceTestRequest(t *testing.T) *dhcpv4.DHCPv4 {
	t.Helper()

	request, err := dhcpv4.NewDiscovery(
		net.HardwareAddr{2, 0, 0, 0, 0, 2},
		dhcpv4.WithBroadcast(true),
	)
	if err != nil {
		t.Fatal(err)
	}

	return request
}

func TestManagedDHCPRequestAdmission(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*dhcpv4.DHCPv4)
	}{
		{
			name: "boot-reply",
			modify: func(request *dhcpv4.DHCPv4) {
				request.OpCode = dhcpv4.OpcodeBootReply
			},
		},
		{
			name: "empty-hardware-address",
			modify: func(request *dhcpv4.DHCPv4) {
				request.ClientHWAddr = nil
			},
		},
		{
			name: "zero-hardware-address",
			modify: func(request *dhcpv4.DHCPv4) {
				request.ClientHWAddr = make(net.HardwareAddr, 6)
			},
		},
		{
			name: "multicast-hardware-address",
			modify: func(request *dhcpv4.DHCPv4) {
				request.ClientHWAddr[0] = 1
			},
		},
		{
			name: "gateway-hardware-address",
			modify: func(request *dhcpv4.DHCPv4) {
				request.ClientHWAddr = net.HardwareAddr{
					0x5a, 0x94, 0xef, 0xe4, 0x0c, 0xdd,
				}
			},
		},
		{
			name: "relay",
			modify: func(request *dhcpv4.DHCPv4) {
				request.GatewayIPAddr = net.IPv4(192, 0, 2, 1)
			},
		},
		{
			name: "release",
			modify: func(request *dhcpv4.DHCPv4) {
				request.UpdateOption(
					dhcpv4.OptMessageType(dhcpv4.MessageTypeRelease),
				)
			},
		},
		{
			name: "unsupported-inform",
			modify: func(request *dhcpv4.DHCPv4) {
				request.UpdateOption(
					dhcpv4.OptMessageType(dhcpv4.MessageTypeInform),
				)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := newDHCPServiceTestRequest(t)
			tt.modify(request)

			if _, accepted := dhcpRequestType(request); accepted {
				t.Fatal("invalid or unsupported DHCP request admitted")
			}
		})
	}

	request := newDHCPServiceTestRequest(t)

	if replyType, accepted := dhcpRequestType(request); !accepted ||
		replyType != dhcpv4.MessageTypeOffer {
		t.Fatal("valid discovery not admitted")
	}

	request.UpdateOption(
		dhcpv4.OptMessageType(dhcpv4.MessageTypeRequest),
	)

	if replyType, accepted := dhcpRequestType(request); !accepted ||
		replyType != dhcpv4.MessageTypeAck {
		t.Fatal("valid request not admitted")
	}
}

func TestManagedDHCPLeaseContract(t *testing.T) {
	pool, err := newDHCPPool()
	if err != nil {
		t.Fatal(err)
	}

	request := newDHCPServiceTestRequest(t)

	offer, err := buildDHCPReply(
		pool, request, dhcpv4.MessageTypeOffer,
	)
	if err != nil {
		t.Fatal(err)
	}

	assertDHCPTestConfiguration(t, offer)

	if !offer.YourIPAddr.Equal(net.IPv4(192, 168, 127, 2)) {
		t.Fatal("default guest address changed")
	}

	leaseRequest, err := dhcpv4.NewRequestFromOffer(offer)
	if err != nil {
		t.Fatal(err)
	}

	ack, err := buildDHCPReply(
		pool, leaseRequest, dhcpv4.MessageTypeAck,
	)
	if err != nil {
		t.Fatal(err)
	}

	assertDHCPTestConfiguration(t, ack)

	if !ack.YourIPAddr.Equal(offer.YourIPAddr) {
		t.Fatal("existing lease address changed")
	}

	if len(pool.Leases()) != 3 {
		t.Fatal("unexpected number of address pool entries")
	}
}

func TestManagedDHCPPoolExhaustion(t *testing.T) {
	pool, err := newDHCPPool()
	if err != nil {
		t.Fatal(err)
	}

	const available = 253

	for i := 1; i <= available; i++ {
		request := newDHCPServiceTestRequest(t)

		request.ClientHWAddr = net.HardwareAddr{
			2, 0, 0, 0, 1, testutil.CheckedByte(t, i),
		}

		reply, err := buildDHCPReply(
			pool, request, dhcpv4.MessageTypeOffer,
		)
		if err != nil {
			t.Fatal(err)
		}

		assertDHCPTestConfiguration(t, reply)
	}

	// Gateway and broadcast reservations plus 253 guest leases.
	if len(pool.Leases()) != available+2 {
		t.Fatal("incorrect bounded DHCP pool size")
	}

	overflow := newDHCPServiceTestRequest(t)

	if _, err := buildDHCPReply(
		pool, overflow, dhcpv4.MessageTypeOffer,
	); err == nil {
		t.Fatal("exhausted pool allocated another address")
	}

	if len(pool.Leases()) != available+2 {
		t.Fatal("exhausted pool grew unexpectedly")
	}

	// Existing clients remain operational at full capacity.
	existing := newDHCPServiceTestRequest(t)
	existing.ClientHWAddr = net.HardwareAddr{2, 0, 0, 0, 1, 1}

	reply, err := buildDHCPReply(
		pool, existing, dhcpv4.MessageTypeAck,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !reply.YourIPAddr.Equal(net.IPv4(192, 168, 127, 2)) {
		t.Fatal("existing lease changed during pool exhaustion")
	}
}

type blockingDHCPPacketConn struct {
	net.PacketConn

	packet    []byte
	entered   chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	reads     atomic.Int32
}

func (c *blockingDHCPPacketConn) ReadFrom(
	buffer []byte,
) (int, net.Addr, error) {
	if c.reads.Add(1) != 1 {
		<-c.closed
		return 0, nil, net.ErrClosed
	}

	n := copy(buffer, c.packet)

	return n, &net.UDPAddr{
		IP:   net.IPv4zero,
		Port: dhcpClientPort,
	}, nil
}

func (c *blockingDHCPPacketConn) WriteTo(
	_ []byte,
	_ net.Addr,
) (int, error) {
	close(c.entered)
	<-c.closed

	return 0, net.ErrClosed
}

func (c *blockingDHCPPacketConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
	})

	return nil
}

func TestManagedDHCPServiceSynchronousDrain(t *testing.T) {
	pool, err := newDHCPPool()
	if err != nil {
		t.Fatal(err)
	}

	request := newDHCPServiceTestRequest(t)

	conn := &blockingDHCPPacketConn{
		packet:  request.ToBytes(),
		entered: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	defer testutil.CloseResource(t, conn)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	service := &dhcpService{
		conn:   conn,
		pool:   pool,
		logger: slog.New(slog.DiscardHandler),
	}

	done := make(chan error, 1)

	go func() {
		done <- service.serve(ctx)
	}()

	drained := false

	defer func() {
		cancel()
		testutil.CloseResource(t, conn)

		if drained {
			return
		}

		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) &&
				!errors.Is(err, net.ErrClosed) {
				t.Errorf("DHCP cleanup: %v", err)
			}

		case <-time.After(5 * time.Second):
			t.Error("DHCP service cleanup timeout")
		}
	}()

	select {
	case <-conn.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("DHCP reply processing did not start")
	}

	// Hold the first request at the delivery boundary.
	// No second receive may occur while it is active.
	if conn.reads.Load() != 1 {
		t.Fatal("DHCP receive advanced before request completion")
	}

	cancel()

	select {
	case err := <-done:
		drained = true
		t.Fatalf("DHCP service exited before active delivery ended: %v", err)

	default:
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		drained = true

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected DHCP shutdown result: %v", err)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("active DHCP request did not drain")
	}

	if conn.reads.Load() != 1 {
		t.Fatal("new DHCP request admitted during shutdown")
	}

	t.Log("PASS: DHCP request processing is synchronous")
	t.Log("PASS: Active reply delivery drained before service exit")
	t.Log("PASS: No new DHCP requests admitted during shutdown")
}
