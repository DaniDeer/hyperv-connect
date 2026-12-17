package transport

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// Combo is a transport that delegates both TCP and UDP operations
// to separate specialized transport implementations.
//
// This allows using a single Transport interface for applications
// that need both TCP and UDP connectivity.
type Combo struct {
	tcp Transport
	udp Transport
}

// NewCombo creates a combined transport using separate TCP and UDP providers.
func NewCombo(tcpTransport, udpTransport Transport) (*Combo, error) {
	if tcpTransport == nil {
		return nil, fmt.Errorf("TCP transport required")
	}
	if udpTransport == nil {
		return nil, fmt.Errorf("UDP transport required")
	}

	return &Combo{
		tcp: tcpTransport,
		udp: udpTransport,
	}, nil
}

// ConnectTCP delegates to the TCP transport.
func (c *Combo) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return c.tcp.ConnectTCP(ctx, destination)
}

// ConnectUDP delegates to the UDP transport.
func (c *Combo) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return c.udp.ConnectUDP(ctx, destination)
}
