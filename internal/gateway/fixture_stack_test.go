package gateway

import (
	"context"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

func newTestIPv4Stack(
	t *testing.T,
	ip [4]byte,
) (*stack.Stack, *channel.Endpoint) {
	t.Helper()

	endpoint := channel.New(256, 1500, "")

	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{
			ipv4.NewProtocol,
		},
		TransportProtocols: []stack.TransportProtocolFactory{
			tcp.NewProtocol,
			udp.NewProtocol,
		},
	})

	t.Cleanup(func() {
		s.Destroy()
		endpoint.Close()
	})

	if err := s.CreateNIC(1, endpoint); err != nil {
		t.Fatalf("create NIC: %v", err)
	}

	if err := s.AddProtocolAddress(
		1,
		tcpip.ProtocolAddress{
			Protocol: ipv4.ProtocolNumber,
			AddressWithPrefix: tcpip.AddrFrom4(ip).
				WithPrefix(),
		},
		stack.AddressProperties{},
	); err != nil {
		t.Fatalf("add address: %v", err)
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFrom4([4]byte{ip[0], ip[1], ip[2], 0}),
		tcpip.MaskFromBytes(
			[]byte{255, 255, 255, 0},
		),
	)
	if err != nil {
		t.Fatalf("create subnet: %v", err)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         1,
		},
	})

	return s, endpoint
}

func transferTestPackets(
	ctx context.Context,
	src, dst *channel.Endpoint,
) {
	for {
		packet := src.ReadContext(ctx)
		if packet == nil {
			return
		}

		inbound := stack.NewPacketBuffer(
			stack.PacketBufferOptions{
				Payload: packet.ToBuffer(),
			},
		)

		packet.DecRef()

		dst.InjectInbound(
			ipv4.ProtocolNumber,
			inbound,
		)

		inbound.DecRef()
	}
}
