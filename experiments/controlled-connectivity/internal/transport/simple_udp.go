package transport

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"controlled-connectivity/internal/relay"
)

// SimpleUDP implements a per-flow UDP transport.
//
// Unlike TCP, UDP is connectionless. However, we model UDP flows
// as "connections" to the same destination for consistent API.
//
// Architecture:
// - Each UDP "connection" gets its own UDP socket bound to :0 (ephemeral port)
// - Sends use WriteTo() to destination
// - Receives use ReadFromUDP() with timeout-based read deadlines
// - Close is idempotent and concurrency-safe
// - Connections are closed explicitly or through context cancellation
//
// Lifecycle:
// - Socket remains open until Close() or context cancellation
// - Context cancellation automatically releases socket resources
// - Read timeout affects individual Read() calls, not connection lifetime
// - Explicit Close() unregisters the cancellation callback
type SimpleUDP struct {
	config *Config
}

// NewSimpleUDP creates a simple per-flow UDP transport.
func NewSimpleUDP(config *Config) (*SimpleUDP, error) {
	if config == nil {
		return nil, fmt.Errorf("config required")
	}

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &SimpleUDP{
		config: config,
	}, nil
}

// ConnectTCP is not supported by UDP-only transport.
func (t *SimpleUDP) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	return nil, fmt.Errorf("UDP transport does not support TCP; use Combo transport")
}

// ConnectUDP establishes a UDP "connection" to the destination.
//
// Each UDP flow gets its own UDP socket. While UDP is connectionless,
// we model it as a connection for API consistency.
//
// The returned DatagramConnection:
// - Is specific to this destination
// - Has independent send/receive semantics
// - Preserves datagram boundaries
// - Is not shared with other flows
func (t *SimpleUDP) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error: %w", err)
	}

	if !destination.IsValid() {
		return nil, fmt.Errorf("invalid destination: %v", destination)
	}

	// Enforce remote peer validation: destination cannot be unspecified
	if destination.Addr().IsUnspecified() {
		return nil, fmt.Errorf("destination cannot be unspecified (0.0.0.0 or ::)")
	}

	// Create a UDP socket bound to ephemeral local port
	addr := net.UDPAddr{
		IP:   net.IPv4zero,
		Port: 0,
	}

	conn, err := net.ListenUDP("udp", &addr)
	if err != nil {
		return nil, fmt.Errorf("listen UDP failed: %w", err)
	}

	// Create datagram connection wrapper
	dc := &simpleUDPConn{
		conn:        conn,
		destination: destination,
		timeout:     t.config.ConnectTimeout,
		ctx:         ctx,
		mu:          &sync.Mutex{},
	}

	dc.mu.Lock()

	dc.stopCancellation = context.AfterFunc(ctx, func() {
		_ = dc.Close()
	})

	dc.mu.Unlock()

	if err := ctx.Err(); err != nil {
		_ = dc.Close()
		return nil, err
	}

	return dc, nil
}

// simpleUDPConn wraps a single UDP socket for one "connection".
type simpleUDPConn struct {
	conn        *net.UDPConn
	destination netip.AddrPort
	timeout     time.Duration
	ctx         context.Context

	mu               *sync.Mutex
	closed           bool
	stopCancellation func() bool
}

// Read receives one datagram from the configured remote peer.
//
// Context cancellation closes the underlying socket and
// interrupts pending reads.
//
// The read timeout applies to the individual operation,
// not to the lifetime of the connection.
func (c *simpleUDPConn) Read() ([]byte, error) {
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}

	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()

	if closed {
		return nil, net.ErrClosed
	}

	deadline := time.Time{}

	if ctxDeadline, ok := c.ctx.Deadline(); ok {
		deadline = ctxDeadline
	}

	if c.timeout > 0 {
		timeoutDeadline := time.Now().Add(c.timeout)

		if deadline.IsZero() ||
			timeoutDeadline.Before(deadline) {
			deadline = timeoutDeadline
		}
	}

	if err := c.conn.SetReadDeadline(deadline); err != nil {
		if ctxErr := c.ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		return nil, fmt.Errorf("set read deadline: %w", err)
	}

	buf := make([]byte, 65535)

	n, remoteAddr, err := c.conn.ReadFromUDP(buf)
	if err != nil {
		if ctxErr := c.ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		if netErr, ok := err.(net.Error); ok &&
			netErr.Timeout() {
			return nil, fmt.Errorf("read timeout: %w", err)
		}

		return nil, fmt.Errorf("read failed: %w", err)
	}

	if err := c.ctx.Err(); err != nil {
		return nil, err
	}

	if remoteAddr == nil {
		return nil, fmt.Errorf("missing UDP peer address")
	}

	remote := remoteAddr.AddrPort()
	remote = netip.AddrPortFrom(
		remote.Addr().Unmap(),
		remote.Port(),
	)

	if remote != c.destination {
		return nil, fmt.Errorf("unexpected UDP peer")
	}

	return buf[:n], nil
}

// Write sends one datagram to the destination.
// Returns immediately if the context is cancelled.
func (c *simpleUDPConn) Write(payload []byte) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("connection closed")
	}
	c.mu.Unlock()

	// Check if context is already cancelled
	select {
	case <-c.ctx.Done():
		return c.ctx.Err()
	default:
	}

	if len(payload) == 0 {
		return fmt.Errorf("empty payload")
	}

	// Enforce MTU limit.
	// - Typical Ethernet MTU: 1500 bytes
	// - QUIC initial packet minimum: 1200 bytes
	// - UDP datagram max: 65535 bytes (minus IP/UDP headers, typically ~65507 usable)
	// We use 65535 as the hard limit to match standard UDP behavior.
	const maxDatagramSize = 65535
	if len(payload) > maxDatagramSize {
		return fmt.Errorf("datagram too large: %d bytes (max %d)", len(payload), maxDatagramSize)
	}

	// Convert destination to net.UDPAddr
	udpAddr := net.UDPAddr{
		IP:   net.ParseIP(c.destination.Addr().String()),
		Port: int(c.destination.Port()),
	}

	n, err := c.conn.WriteToUDP(payload, &udpAddr)
	if err != nil {
		return fmt.Errorf("write failed: %w", err)
	}

	if n != len(payload) {
		return fmt.Errorf("partial write: %d of %d bytes", n, len(payload))
	}

	return nil
}

// Close closes the UDP connection.
//
// Close is idempotent and concurrency-safe.
// Closing interrupts pending I/O, unregisters the
// cancellation callback, and releases socket resources.
func (c *simpleUDPConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil
	}

	c.closed = true

	if c.stopCancellation != nil {
		c.stopCancellation()
	}

	if c.conn != nil {
		return c.conn.Close()
	}

	return nil
}

// Context returns the context associated with this connection.
func (c *simpleUDPConn) Context() context.Context {
	return c.ctx
}

// LocalAddr returns the local address of this connection.
func (c *simpleUDPConn) LocalAddr() netip.AddrPort {
	if c.conn == nil {
		return netip.AddrPort{}
	}

	addr := c.conn.LocalAddr().(*net.UDPAddr)
	ap, _ := netip.ParseAddrPort(addr.String())
	return ap
}

// RemoteAddr returns the destination address.
func (c *simpleUDPConn) RemoteAddr() netip.AddrPort {
	return c.destination
}
