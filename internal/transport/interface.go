package transport

import (
	"context"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// Transport establishes TCP and UDP connections.
//
// Callers must enforce destination authorization before
// establishing connections.
//
// Implementations must preserve applicable network access
// controls and honor context cancellation during connection
// establishment.
type Transport interface {
	// ConnectTCP establishes a TCP connection.
	//
	// The returned connection preserves ordered byte-stream
	// delivery and supports half-close.
	// The caller owns the connection and must close it.
	ConnectTCP(
		ctx context.Context,
		destination netip.AddrPort,
	) (relay.Connection, error)

	// ConnectUDP establishes a UDP flow.
	//
	// The returned connection preserves datagram boundaries.
	// Context cancellation releases the underlying socket.
	// The caller may also close the connection explicitly.
	ConnectUDP(
		ctx context.Context,
		destination netip.AddrPort,
	) (relay.DatagramConnection, error)
}
