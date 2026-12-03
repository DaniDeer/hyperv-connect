package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

const (
	serviceID    = "00000400-FACB-11E6-BD58-64006A7986D3"
	maxFrameSize = 4096
)

var (
	gatewayIP  = net.IP{192, 168, 127, 1}
	guestIP    = net.IP{192, 168, 127, 2}
	gatewayMAC = net.HardwareAddr{0x5a, 0x94, 0xef, 0xe4, 0x0c, 0xdd}
	guestMAC   = net.HardwareAddr{0x5a, 0x94, 0xef, 0xe4, 0x0c, 0xee}
)

func main() {
	vmID := flag.String("vm-id", "", "Authorized Hyper-V VM ID")
	flag.Parse()

	vm, err := guid.FromString(*vmID)
	if err != nil {
		log.Fatal("Invalid VM ID: ", err)
	}

	service, err := guid.FromString(serviceID)
	if err != nil {
		log.Fatal(err)
	}

	listener, err := winio.ListenHvsock(&winio.HvsockAddr{
		VMID:      winio.HvsockGUIDWildcard(),
		ServiceID: service,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	log.Println("Isolated TAP networking experiment")
	log.Println("External forwarding: disabled")
	log.Println("Waiting for authorized VM...")

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}

		remote, ok := conn.RemoteAddr().(*winio.HvsockAddr)
		if !ok || remote.VMID != vm {
			conn.Close()
			log.Println("Rejected unauthorized VM")
			continue
		}

		log.Println("Authorized VM connected")

		if err := serve(conn); err != nil {
			log.Printf("Session ended: %v", err)
		}

		conn.Close()
	}
}

func serve(conn net.Conn) error {
	reader := bufio.NewReader(conn)

	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}

	req, err := http.ReadRequest(reader)
	if err != nil {
		return err
	}
	defer req.Body.Close()

	if req.Method != http.MethodPost ||
		req.URL.Path != "/connect" ||
		req.ContentLength != 0 ||
		len(req.TransferEncoding) != 0 {
		return fmt.Errorf("invalid connection request")
	}

	if err := conn.SetDeadline(time.Time{}); err != nil {
		return err
	}

	log.Println("Ethernet transport established")

	for {
		var size uint16

		if err := binary.Read(reader, binary.LittleEndian, &size); err != nil {
			return err
		}

		if size < 14 || size > maxFrameSize {
			return fmt.Errorf("invalid frame size: %d", size)
		}

		frame := make([]byte, int(size))

		if _, err := io.ReadFull(reader, frame); err != nil {
			return err
		}

		reply, err := handleFrame(frame)
		if err != nil {
			return err
		}

		if len(reply) == 0 {
			continue
		}

		if err := binary.Write(
			conn, binary.LittleEndian, uint16(len(reply)),
		); err != nil {
			return err
		}

		n, err := conn.Write(reply)
		if err != nil {
			return err
		}
		if n != len(reply) {
			return io.ErrShortWrite
		}
	}
}

func handleFrame(frame []byte) ([]byte, error) {
	packet := gopacket.NewPacket(
		frame,
		layers.LayerTypeEthernet,
		gopacket.Default,
	)

	if packet.ErrorLayer() != nil {
		return nil, nil
	}

	eth, ok := packet.Layer(
		layers.LayerTypeEthernet,
	).(*layers.Ethernet)

	if !ok || !bytes.Equal(eth.SrcMAC, guestMAC) {
		return nil, nil
	}

	switch eth.EthernetType {
	case layers.EthernetTypeARP:
		return handleARP(packet)

	case layers.EthernetTypeIPv4:
		if !bytes.Equal(eth.DstMAC, gatewayMAC) {
			return nil, nil
		}
		return handleICMP(packet)

	default:
		return nil, nil
	}
}

func handleARP(packet gopacket.Packet) ([]byte, error) {
	arp, ok := packet.Layer(
		layers.LayerTypeARP,
	).(*layers.ARP)

	if !ok ||
		arp.Operation != layers.ARPRequest ||
		arp.AddrType != layers.LinkTypeEthernet ||
		arp.Protocol != layers.EthernetTypeIPv4 ||
		arp.HwAddressSize != 6 ||
		arp.ProtAddressSize != 4 ||
		!bytes.Equal(arp.SourceHwAddress, guestMAC) ||
		!net.IP(arp.SourceProtAddress).Equal(guestIP) ||
		!net.IP(arp.DstProtAddress).Equal(gatewayIP) {
		return nil, nil
	}

	log.Println("ARP: gateway address requested")

	return serialize(
		&layers.Ethernet{
			SrcMAC:       gatewayMAC,
			DstMAC:       guestMAC,
			EthernetType: layers.EthernetTypeARP,
		},
		&layers.ARP{
			AddrType:          layers.LinkTypeEthernet,
			Protocol:          layers.EthernetTypeIPv4,
			HwAddressSize:     6,
			ProtAddressSize:   4,
			Operation:         layers.ARPReply,
			SourceHwAddress:   gatewayMAC,
			SourceProtAddress: gatewayIP.To4(),
			DstHwAddress:      guestMAC,
			DstProtAddress:    guestIP.To4(),
		},
	)
}

func handleICMP(packet gopacket.Packet) ([]byte, error) {
	ip, ok := packet.Layer(
		layers.LayerTypeIPv4,
	).(*layers.IPv4)

	if !ok ||
		!ip.SrcIP.Equal(guestIP) ||
		!ip.DstIP.Equal(gatewayIP) ||
		ip.Protocol != layers.IPProtocolICMPv4 ||
		ip.FragOffset != 0 ||
		ip.Flags&layers.IPv4MoreFragments != 0 {
		return nil, nil
	}

	icmp, ok := packet.Layer(
		layers.LayerTypeICMPv4,
	).(*layers.ICMPv4)

	if !ok ||
		icmp.TypeCode.Type() != layers.ICMPv4TypeEchoRequest ||
		icmp.TypeCode.Code() != 0 {
		return nil, nil
	}

	log.Printf("ICMP: echo request, sequence=%d", icmp.Seq)

	return serialize(
		&layers.Ethernet{
			SrcMAC:       gatewayMAC,
			DstMAC:       guestMAC,
			EthernetType: layers.EthernetTypeIPv4,
		},
		&layers.IPv4{
			Version:  4,
			IHL:      5,
			TTL:      64,
			Protocol: layers.IPProtocolICMPv4,
			SrcIP:    gatewayIP,
			DstIP:    guestIP,
		},
		&layers.ICMPv4{
			TypeCode: layers.CreateICMPv4TypeCode(
				layers.ICMPv4TypeEchoReply, 0,
			),
			Id:  icmp.Id,
			Seq: icmp.Seq,
		},
		gopacket.Payload(icmp.Payload),
	)
}

func serialize(parts ...gopacket.SerializableLayer) ([]byte, error) {
	buffer := gopacket.NewSerializeBuffer()

	err := gopacket.SerializeLayers(
		buffer,
		gopacket.SerializeOptions{
			FixLengths:       true,
			ComputeChecksums: true,
		},
		parts...,
	)

	return buffer.Bytes(), err
}
