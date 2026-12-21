package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func TestUDPDispatchAfterRuntimeDrain(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	r := newTestRuntimeObservability(t)
	r.lifecycle = lifecycle.New(ctx)

	defer r.lifecycle.Stop()

	host, hostEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 1},
	)

	client, clientEndpoint := newTestIPv4Stack(
		t,
		[4]byte{192, 0, 2, 2},
	)

	p, err := policy.NewWithUDP("", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := registerUDPHandler(
		host,
		r.lifecycle,
		p,
		ForwardingAuditOnly,
		nil,
		r.flowObserver,
		r.udpAudit,
		config.ResourceSettings{},
	); err != nil {
		t.Fatal(err)
	}

	destination := tcpip.FullAddress{
		NIC: 1,
		Addr: tcpip.AddrFrom4(
			[4]byte{192, 0, 2, 1},
		),
		Port: 9443,
	}

	conn, err := gonet.DialUDP(
		client,
		nil,
		&destination,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = conn.Close()
	}()

	if _, err := conn.Write(
		[]byte("UDP lifecycle qualification"),
	); err != nil {
		t.Fatal(err)
	}

	packet := clientEndpoint.ReadContext(ctx)
	if packet == nil {
		t.Fatal("client did not generate UDP packet")
	}

	defer packet.DecRef()

	inject := func() {
		inbound := stack.NewPacketBuffer(
			stack.PacketBufferOptions{
				Payload: packet.ToBuffer(),
			},
		)

		hostEndpoint.InjectInbound(
			ipv4.ProtocolNumber,
			inbound,
		)

		inbound.DecRef()
	}

	requests := func() int64 {
		return capacityMetric(
			t,
			ctx,
			r,
			"hyperv_connect.flow.requests",
			"udp",
			"",
			"",
		)
	}

	rejections := func() int64 {
		return capacityMetric(
			t,
			ctx,
			r,
			"hyperv_connect.flow.rejections",
			"udp",
			"reason",
			"policy",
		)
	}

	inject()

	if requests() != 1 || rejections() != 1 {
		t.Fatal("initial UDP policy rejection was not recorded")
	}

	t.Log("PASS: Active UDP dispatch recorded policy rejection")

	r.lifecycle.Stop()

	if err := r.lifecycle.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining UDP dispatch ownership")
	}

	inject()

	if requests() != 1 || rejections() != 1 {
		t.Fatal("UDP traffic modified telemetry after runtime drain")
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("UDP traffic admitted after shutdown")
	}

	t.Log("PASS: No UDP telemetry activity after runtime drain")
}
