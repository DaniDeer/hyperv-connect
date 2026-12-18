package gateway

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const maxTestEthernetFrame = 65535

// writeTestEthernetFrame writes an Ethernet frame using HyperKit framing.
func writeTestEthernetFrame(
	conn net.Conn,
	frame []byte,
) error {
	if len(frame) < header.EthernetMinimumSize ||
		len(frame) > maxTestEthernetFrame {
		return fmt.Errorf(
			"invalid Ethernet frame size: %d",
			len(frame),
		)
	}

	packet := make([]byte, 2+len(frame))

	binary.LittleEndian.PutUint16(
		packet[:2],
		uint16(len(frame)), // #nosec G115 -- Frame length validated against the uint16 maximum.
	)

	copy(packet[2:], frame)

	n, err := conn.Write(packet)
	if err != nil {
		return err
	}

	if n != len(packet) {
		return io.ErrShortWrite
	}

	return nil
}

// readTestEthernetFrame reads an Ethernet frame using HyperKit framing.
func readTestEthernetFrame(
	conn net.Conn,
) ([]byte, error) {
	var sizeBuffer [2]byte

	if _, err := io.ReadFull(
		conn,
		sizeBuffer[:],
	); err != nil {
		return nil, err
	}

	size := int(
		binary.LittleEndian.Uint16(sizeBuffer[:]),
	)

	if size < header.EthernetMinimumSize {
		return nil, fmt.Errorf(
			"invalid Ethernet frame size: %d",
			size,
		)
	}

	frame := make([]byte, size)

	if _, err := io.ReadFull(
		conn,
		frame,
	); err != nil {
		return nil, err
	}

	return frame, nil
}

// sendTestEthernetPackets forwards outgoing guest packets
// to the runtime using HyperKit framing.
func sendTestEthernetPackets(
	ctx context.Context,
	endpoint *channel.Endpoint,
	conn net.Conn,
) error {
	for {
		packet := endpoint.ReadContext(ctx)
		if packet == nil {
			return ctx.Err()
		}

		view := packet.ToView()
		err := writeTestEthernetFrame(
			conn,
			view.AsSlice(),
		)

		view.Release()
		packet.DecRef()

		if err != nil {
			return err
		}
	}
}

// receiveTestEthernetPackets injects incoming Ethernet
// frames into the guest link endpoint.
func receiveTestEthernetPackets(
	ctx context.Context,
	conn net.Conn,
	endpoint *channel.Endpoint,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		frame, err := readTestEthernetFrame(conn)
		if err != nil {
			return err
		}

		packet := stack.NewPacketBuffer(
			stack.PacketBufferOptions{
				Payload: buffer.MakeWithData(frame),
			},
		)

		endpoint.InjectInbound(0, packet)
		packet.DecRef()
	}
}

// newTestEthernetClient creates a guest stack connected
// through an Ethernet-capable channel endpoint.
func newTestEthernetClient(
	t testing.TB,
) (*stack.Stack, *channel.Endpoint) {
	t.Helper()

	const clientNIC tcpip.NICID = 1

	clientMAC := tcpip.LinkAddress(
		"\x02\x00\x00\x00\x00\x02",
	)

	endpoint := channel.New(
		256,
		mtu,
		clientMAC,
	)

	linkEndpoint := ethernet.New(endpoint)

	s := stack.New(stack.Options{
		NetworkProtocols: []stack.NetworkProtocolFactory{
			ipv4.NewProtocol,
			arp.NewProtocol,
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

	if err := s.CreateNIC(
		clientNIC,
		linkEndpoint,
	); err != nil {
		t.Fatalf("create Ethernet NIC: %v", err)
	}

	clientAddress := tcpip.AddrFrom4(
		[4]byte{192, 168, 127, 2},
	)

	if err := s.AddProtocolAddress(
		clientNIC,
		tcpip.ProtocolAddress{
			Protocol: ipv4.ProtocolNumber,
			AddressWithPrefix: tcpip.AddressWithPrefix{
				Address:   clientAddress,
				PrefixLen: 24,
			},
		},
		stack.AddressProperties{},
	); err != nil {
		t.Fatalf("add client address: %v", err)
	}

	network, err := tcpip.NewSubnet(
		tcpip.AddrFrom4(
			[4]byte{192, 168, 127, 0},
		),
		tcpip.MaskFromBytes(
			[]byte{255, 255, 255, 0},
		),
	)
	if err != nil {
		t.Fatalf("create client subnet: %v", err)
	}

	gateway := tcpip.AddrFrom4Slice(
		net.ParseIP(gatewayIP).To4(),
	)

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: network,
			NIC:         clientNIC,
		},
		{
			Destination: header.IPv4EmptySubnet,
			Gateway:     gateway,
			NIC:         clientNIC,
		},
	})

	return s, endpoint
}
