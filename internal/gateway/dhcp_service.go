package gateway

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"

	"gvisor.dev/gvisor/pkg/tcpip/header"
)

const (
	dhcpServerPort     = 67
	dhcpClientPort     = 68
	maxDHCPRequestSize = 4096
	dhcpLeaseDuration  = time.Hour
)

// dhcpService serves the isolated VM network synchronously.
//
// Reception, validation, address assignment and reply delivery
// all execute inside the single runtime-owned service worker.
type dhcpService struct {
	conn   net.PacketConn
	pool   *tap.IPPool
	logger *slog.Logger
}

func (s *dhcpService) serve(ctx context.Context) error {
	buffer := make([]byte, maxIPv4UDPPayload)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, peer, err := s.conn.ReadFrom(buffer)
		if err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if n > maxDHCPRequestSize {
			continue
		}

		remote, ok := peer.(*net.UDPAddr)
		if !ok || remote.Port != dhcpClientPort {
			continue
		}

		request, err := dhcpv4.FromBytes(buffer[:n])
		if err != nil {
			continue
		}

		replyType, accepted := dhcpRequestType(request)
		if !accepted {
			continue
		}

		reply, err := buildDHCPReply(s.pool, request, replyType)
		if err != nil {
			s.logger.Warn(
				"service.response.failed",
				slog.String("reason", "reply_failed"),
			)

			continue
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if remote.IP == nil || remote.IP.Equal(net.IPv4zero) {
			remote = &net.UDPAddr{
				IP:   net.IPv4bcast,
				Port: dhcpClientPort,
			}
		}

		payload := reply.ToBytes()

		n, err = s.conn.WriteTo(payload, remote)
		if err != nil || n != len(payload) {
			if ctx.Err() == nil {
				s.logger.Warn(
					"service.response.failed",
					slog.String("reason", "write_failed"),
				)
			}
		}
	}
}

// dhcpRequestType accepts only supported requests from directly
// attached Ethernet clients before allocating an address.
func dhcpRequestType(
	request *dhcpv4.DHCPv4,
) (dhcpv4.MessageType, bool) {
	if request == nil ||
		request.OpCode != dhcpv4.OpcodeBootRequest ||
		request.HWType != iana.HWTypeEthernet ||
		len(request.ClientHWAddr) != 6 ||
		request.ClientHWAddr[0]&1 != 0 ||
		bytes.Equal(request.ClientHWAddr, make([]byte, 6)) ||
		request.ClientHWAddr.String() == gatewayMAC ||
		!request.GatewayIPAddr.Equal(net.IPv4zero) {
		return 0, false
	}

	switch request.MessageType() {
	case dhcpv4.MessageTypeDiscover:
		return dhcpv4.MessageTypeOffer, true

	case dhcpv4.MessageTypeRequest:
		return dhcpv4.MessageTypeAck, true

	default:
		return 0, false
	}
}

// buildDHCPReply preserves the existing gateway lease options.
//
// Packet serialization and option encoding remain owned by
// the pinned DHCP library.
func buildDHCPReply(
	pool *tap.IPPool,
	request *dhcpv4.DHCPv4,
	replyType dhcpv4.MessageType,
) (*dhcpv4.DHCPv4, error) {
	reply, err := dhcpv4.NewReplyFromRequest(request)
	if err != nil {
		return nil, fmt.Errorf("create DHCP reply: %w", err)
	}

	gateway := net.ParseIP(gatewayIP)

	reply.UpdateOption(dhcpv4.OptServerIdentifier(gateway))
	reply.UpdateOption(dhcpv4.OptIPAddressLeaseTime(dhcpLeaseDuration))
	reply.UpdateOption(dhcpv4.OptMessageType(replyType))

	reply.UpdateOption(dhcpv4.Option{
		Code:  dhcpv4.OptionSubnetMask,
		Value: dhcpv4.IP(net.CIDRMask(pool.Mask(), 32)),
	})

	reply.UpdateOption(dhcpv4.Option{
		Code:  dhcpv4.OptionRouter,
		Value: dhcpv4.IP(gateway),
	})

	reply.UpdateOption(dhcpv4.Option{
		Code:  dhcpv4.OptionDomainNameServer,
		Value: dhcpv4.IPs([]net.IP{gateway}),
	})

	reply.UpdateOption(dhcpv4.Option{
		Code:  dhcpv4.OptionInterfaceMTU,
		Value: dhcpv4.Uint16(mtu),
	})

	maxPacketSize := header.IPv4MinimumProcessableDatagramSize

	if size, err := request.MaxMessageSize(); err == nil &&
		size >= header.IPv4MinimumProcessableDatagramSize {
		maxPacketSize = int(size)
	}

	maxPayload := min(mtu, maxPacketSize) -
		header.IPv4MinimumSize -
		header.UDPMinimumSize

	// Reject oversized replies before consuming a pool entry.
	// Replacing the four-byte assigned address does not change
	// the serialized message size.
	if len(reply.ToBytes()) > maxPayload {
		return nil, fmt.Errorf("DHCP reply exceeds available payload")
	}

	ip, err := pool.GetOrAssign(request.ClientHWAddr.String())
	if err != nil {
		return nil, fmt.Errorf("assign DHCP address: %w", err)
	}

	reply.YourIPAddr = net.IP(ip.AsSlice())

	return reply, nil
}
