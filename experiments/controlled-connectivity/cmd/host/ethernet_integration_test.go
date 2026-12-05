package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/transport"

	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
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
		uint16(len(frame)),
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

func TestHyperKitEthernetFrameTransport(t *testing.T) {
	guest, host := net.Pipe()
	defer guest.Close()
	defer host.Close()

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
	t *testing.T,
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
	defer listener.Close()

	serverDone := make(chan error, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()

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

	r, initErr := newNetworkRuntime(
		ctx,
		p,
		forwardingExternalTest,
		provider,
	)

	defer func() {
		cancel()

		guest.Close()
		host.Close()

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
	defer conn.Close()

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
		deniedConn.Close()
		t.Fatal("unauthorized connection accepted")
	}

	if ctx.Err() != nil {
		t.Fatal("policy rejection timed out")
	}

	t.Log("Ethernet gateway policy rejection verified")
}
