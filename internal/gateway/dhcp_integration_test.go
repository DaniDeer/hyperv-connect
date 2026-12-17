package gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"github.com/insomniacslk/dhcp/dhcpv4"
)

const (
	testEthernetHeaderSize = 14
	testIPv4HeaderSize     = 20
	testUDPHeaderSize      = 8
)

// dhcpTestChecksum calculates the IPv4 one's-complement
// checksum for a test packet header.
func dhcpTestChecksum(data []byte) uint16 {
	var sum uint32

	for len(data) >= 2 {
		sum += uint32(binary.BigEndian.Uint16(data[:2]))
		data = data[2:]
	}

	if len(data) != 0 {
		sum += uint32(data[0]) << 8
	}

	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}

	return ^uint16(sum)
}

// buildDHCPTestFrame constructs an Ethernet broadcast
// carrying a DHCP request from an unconfigured IPv4 client.
//
// A zero UDP checksum is valid for IPv4.
func buildDHCPTestFrame(
	t *testing.T,
	mac net.HardwareAddr,
	message *dhcpv4.DHCPv4,
) []byte {
	t.Helper()

	if len(mac) != 6 {
		t.Fatal("invalid Ethernet hardware address")
	}

	payload := message.ToBytes()

	ipLength := testIPv4HeaderSize +
		testUDPHeaderSize +
		len(payload)

	if ipLength > mtu {
		t.Fatal("DHCP test packet exceeds configured MTU")
	}

	frame := make(
		[]byte,
		testEthernetHeaderSize+ipLength,
	)

	copy(
		frame[:6],
		[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	)

	copy(frame[6:12], mac)

	binary.BigEndian.PutUint16(
		frame[12:14],
		0x0800,
	)

	ip := frame[testEthernetHeaderSize : testEthernetHeaderSize+testIPv4HeaderSize]

	ip[0] = 0x45
	ip[8] = 64
	ip[9] = 17

	binary.BigEndian.PutUint16(
		ip[2:4],
		testutil.CheckedUint16(t, ipLength),
	)

	// Source address remains 0.0.0.0.
	copy(ip[16:20], net.IPv4bcast.To4())

	binary.BigEndian.PutUint16(
		ip[10:12],
		dhcpTestChecksum(ip),
	)

	udp := frame[testEthernetHeaderSize+testIPv4HeaderSize:]

	binary.BigEndian.PutUint16(udp[0:2], 68)
	binary.BigEndian.PutUint16(udp[2:4], 67)

	binary.BigEndian.PutUint16(
		udp[4:6],
		testutil.CheckedUint16(t, testUDPHeaderSize+len(payload)),
	)

	copy(udp[testUDPHeaderSize:], payload)

	return frame
}

// readDHCPTestReply extracts a matching DHCP reply from
// the production HyperKit Ethernet transport.
func readDHCPTestReply(
	t *testing.T,
	conn net.Conn,
	request *dhcpv4.DHCPv4,
) *dhcpv4.DHCPv4 {
	t.Helper()

	for {
		frame, err := readTestEthernetFrame(conn)
		if err != nil {
			t.Fatalf("read DHCP Ethernet reply: %v", err)
		}

		if len(frame) < testEthernetHeaderSize+
			testIPv4HeaderSize+
			testUDPHeaderSize {
			continue
		}

		if binary.BigEndian.Uint16(frame[12:14]) != 0x0800 {
			continue
		}

		ip := frame[testEthernetHeaderSize:]

		if ip[0]>>4 != 4 || ip[9] != 17 {
			continue
		}

		headerLength := int(ip[0]&0x0f) * 4

		if headerLength < testIPv4HeaderSize ||
			len(ip) < headerLength+testUDPHeaderSize {
			t.Fatal("invalid DHCP IPv4 header length")
		}

		totalLength := int(
			binary.BigEndian.Uint16(ip[2:4]),
		)

		if totalLength > len(ip) ||
			totalLength < headerLength+testUDPHeaderSize {
			t.Fatal("invalid DHCP IPv4 packet length")
		}

		udp := ip[headerLength:totalLength]

		if binary.BigEndian.Uint16(udp[0:2]) != 67 ||
			binary.BigEndian.Uint16(udp[2:4]) != 68 {
			continue
		}

		length := int(
			binary.BigEndian.Uint16(udp[4:6]),
		)

		if length < testUDPHeaderSize ||
			length > len(udp) {
			t.Fatal("invalid DHCP UDP packet length")
		}

		reply, err := dhcpv4.FromBytes(
			udp[testUDPHeaderSize:length],
		)
		if err != nil {
			t.Fatalf("decode DHCP reply: %v", err)
		}

		if reply.TransactionID != request.TransactionID {
			continue
		}

		if !bytes.Equal(
			reply.ClientHWAddr,
			request.ClientHWAddr,
		) {
			t.Fatal("DHCP reply hardware address mismatch")
		}

		if !net.IP(ip[12:16]).Equal(
			net.ParseIP(gatewayIP),
		) {
			t.Fatal("incorrect DHCP server source address")
		}

		if !net.IP(ip[16:20]).Equal(net.IPv4bcast) {
			t.Fatal("expected broadcast DHCP reply")
		}

		if !bytes.Equal(
			frame[:6],
			[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		) {
			t.Fatal("expected Ethernet broadcast reply")
		}

		return reply
	}
}

func assertDHCPTestConfiguration(
	t *testing.T,
	reply *dhcpv4.DHCPv4,
) {
	t.Helper()

	gateway := net.ParseIP(gatewayIP)

	if !reply.ServerIdentifier().Equal(gateway) {
		t.Fatal("incorrect DHCP server identifier")
	}

	_, network, err := net.ParseCIDR(subnet)
	if err != nil {
		t.Fatal(err)
	}

	address := reply.YourIPAddr

	if address.To4() == nil ||
		!network.Contains(address) ||
		address.Equal(network.IP) ||
		address.Equal(gateway) ||
		address.Equal(net.IPv4(192, 168, 127, 255)) {
		t.Fatalf("invalid DHCP assigned address: %s", address)
	}

	if !bytes.Equal(
		reply.SubnetMask(),
		net.CIDRMask(24, 32),
	) {
		t.Fatal("incorrect DHCP subnet mask")
	}

	routers := reply.Router()

	if len(routers) != 1 ||
		!routers[0].Equal(gateway) {
		t.Fatal("incorrect DHCP default gateway")
	}

	nameservers := reply.DNS()

	if len(nameservers) != 1 ||
		!nameservers[0].Equal(gateway) {
		t.Fatal("incorrect DHCP DNS configuration")
	}

	if reply.IPAddressLeaseTime(0) != time.Hour {
		t.Fatal("incorrect DHCP lease duration")
	}

	interfaceMTU := reply.GetOneOption(
		dhcpv4.OptionInterfaceMTU,
	)

	if len(interfaceMTU) != 2 ||
		binary.BigEndian.Uint16(interfaceMTU) != uint16(mtu) {
		t.Fatal("incorrect DHCP interface MTU")
	}
}

// TestInternalDHCPServiceIsolation exercises DHCP DORA
// through the complete production Ethernet runtime.
//
// No host network interface or native DHCP socket is used.
func TestInternalDHCPServiceIsolation(t *testing.T) {
	testInternalDHCPServiceIsolation(
		t,
		context.Background(),
		&securityProbeTransport{},
	)
}

func testInternalDHCPServiceIsolation(
	t *testing.T,
	parent context.Context,
	provider *securityProbeTransport,
) {
	t.Helper()

	p, err := policy.NewWithUDP("", "")
	if err != nil {
		t.Fatal(err)
	}

	fixture := newTestRuntimeFixture(
		t, parent, p, provider,
	)

	r := fixture.runtime
	guest := fixture.guest

	mac, err := net.ParseMAC(
		"02:00:00:00:00:02",
	)
	if err != nil {
		t.Fatal(err)
	}

	discover, err := dhcpv4.NewDiscovery(
		mac,
		dhcpv4.WithBroadcast(true),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := writeTestEthernetFrame(
		guest,
		buildDHCPTestFrame(t, mac, discover),
	); err != nil {
		t.Fatal(err)
	}

	offer := readDHCPTestReply(
		t,
		guest,
		discover,
	)

	if offer.MessageType() != dhcpv4.MessageTypeOffer {
		t.Fatalf(
			"expected DHCPOFFER, got %v",
			offer.MessageType(),
		)
	}

	assertDHCPTestConfiguration(t, offer)

	t.Logf(
		"PASS: DHCP discovery and offer, address=%s",
		offer.YourIPAddr,
	)

	leaseRequest, err :=
		dhcpv4.NewRequestFromOffer(
			offer,
			dhcpv4.WithBroadcast(true),
		)
	if err != nil {
		t.Fatal(err)
	}

	if !leaseRequest.RequestedIPAddress().Equal(
		offer.YourIPAddr,
	) {
		t.Fatal("incorrect requested DHCP address")
	}

	if err := writeTestEthernetFrame(
		guest,
		buildDHCPTestFrame(t, mac, leaseRequest),
	); err != nil {
		t.Fatal(err)
	}

	ack := readDHCPTestReply(
		t,
		guest,
		leaseRequest,
	)

	if ack.MessageType() != dhcpv4.MessageTypeAck {
		t.Fatalf(
			"expected DHCPACK, got %v",
			ack.MessageType(),
		)
	}

	if !ack.YourIPAddr.Equal(offer.YourIPAddr) {
		t.Fatal("DHCP acknowledged address differs from offer")
	}

	assertDHCPTestConfiguration(t, ack)

	t.Log("PASS: DHCP request and acknowledgement")
	t.Logf(
		"PASS: Lease configuration, address=%s subnet=%s",
		ack.YourIPAddr,
		subnet,
	)
	t.Logf(
		"PASS: Gateway=%s DNS=%s MTU=%d lease=%s",
		gatewayIP,
		gatewayIP,
		mtu,
		ack.IPAddressLeaseTime(0),
	)

	if attempts := provider.snapshot(); len(attempts) != 0 {
		t.Fatalf(
			"DHCP reached external transport: %v",
			attempts,
		)
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("DHCP created external forwarding handlers")
	}

	fixture.quiesce()

	waitCtx, waitCancel := context.WithTimeout(
		context.WithoutCancel(parent),
		5*time.Second,
	)
	defer waitCancel()

	if err := r.lifecycle.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	assertNoExternalForwardingActivity(t, waitCtx, r)

	if len(provider.snapshot()) != 0 {
		t.Fatal("unexpected external DHCP delegation")
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining DHCP forwarding handlers")
	}

	t.Log("PASS: DHCP service isolation")
	t.Log("PASS: Zero external transport attempts")
	t.Log("PASS: Zero external forwarding activity")
}
