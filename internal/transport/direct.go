package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// Direct establishes TCP connections through direct
// socket communication, respecting OS-level network access controls.
//
// This transport mechanism:
// - Uses native operating system socket APIs
// - Respects Windows firewall and routing rules
// - Applies OS-level security policies
// - Requires explicit destination authorization
// - Preserves full network transparency
type Direct struct {
	config *Config
}

// NewDirect creates a transport provider that uses
// direct socket connections with validated configuration.
func NewDirect(config *Config) (*Direct, error) {
	if config == nil {
		return nil, fmt.Errorf("config required")
	}

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &Direct{
		config: config,
	}, nil
}

// ConnectTCP establishes a TCP connection to the destination address
// through direct socket communication.
//
// Connection establishment respects:
// - Context cancellation
// - Configured timeout
// - OS firewall rules
// - System routing policies
// - Network interface availability
//
// Returned connections support half-close semantic required by relay
// infrastructure (implemented by net.TCPConn).
func (t *Direct) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error: %w", err)
	}

	if !destination.IsValid() {
		return nil, fmt.Errorf("invalid destination: %v", destination)
	}

	// Apply timeout to connection establishment
	ctx, cancel := context.WithTimeout(ctx, t.config.ConnectTimeout)
	defer cancel()

	// Dial the destination using OS network stack
	dialer := &net.Dialer{
		Timeout: t.config.ConnectTimeout,
	}

	conn, err := dialer.DialContext(ctx, "tcp", destination.String())
	if err != nil {
		return nil, fmt.Errorf("dial failed: %w", err)
	}

	// Verify we got a TCP connection supporting half-close
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		return nil, errors.Join(
			fmt.Errorf("unexpected connection type: %T", conn),
			conn.Close(),
		)
	}

	return tcpConn, nil
}

// ConnectUDP is not supported by TCP-only transport.
// Use SimpleUDP for UDP connectivity.
func (t *Direct) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("TCP-only transport does not support UDP; use SimpleUDP or Combo transport")
}
