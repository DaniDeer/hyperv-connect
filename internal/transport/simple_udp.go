package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

// SimpleUDP implements a per-flow UDP transport.
//
// Unlike TCP, UDP is connectionless. However, we model UDP flows
// as "connections" to the same destination for consistent API.
//
// Architecture:
// - Each UDP "connection" gets its own UDP socket bound to :0 (ephemeral port)
// - Sends use Write() on a connected UDP socket
// - Receives use Read() with timeout-based read deadlines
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

	if !destination.Addr().Is4() {
		return nil, fmt.Errorf("only IPv4 destinations are supported")
	}

	if destination.Port() == 0 {
		return nil, fmt.Errorf("destination port must be nonzero")
	}

	// Use a dedicated connected UDP socket for each flow.
	// The native socket filters datagrams from unrelated peers.
	dialer := net.Dialer{
		Timeout: t.config.ConnectTimeout,
	}

	socket, err := dialer.DialContext(
		ctx,
		"udp4",
		destination.String(),
	)
	if err != nil {
		return nil, fmt.Errorf("connect UDP failed: %w", err)
	}

	conn := socket.(*net.UDPConn)

	flowCtx, cancel := context.WithCancel(ctx)

	// Create datagram connection wrapper
	dc := &simpleUDPConn{
		conn:        conn,
		destination: destination,
		timeout:     t.config.ConnectTimeout,
		ctx:         flowCtx,
		cancel:      cancel,
		mu:          &sync.Mutex{},
	}

	dc.mu.Lock()

	dc.stopCancellation = context.AfterFunc(flowCtx, func() {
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
	readBuffer [65535]byte

	conn        *net.UDPConn
	destination netip.AddrPort
	timeout     time.Duration
	ctx         context.Context
	cancel      context.CancelFunc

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

	n, err := c.conn.Read(c.readBuffer[:])
	if err != nil {
		if ctxErr := c.ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		var netErr net.Error

		if errors.As(err, &netErr) &&
			netErr.Timeout() {
			return nil, fmt.Errorf("read timeout: %w", err)
		}

		return nil, fmt.Errorf("read failed: %w", err)
	}

	if err := c.ctx.Err(); err != nil {
		return nil, err
	}

	return c.readBuffer[:n], nil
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

	// Maximum IPv4 UDP payload with a minimum IPv4 header.
	// Interface MTU and path fragmentation are separate concerns.
	const maxDatagramSize = 65507
	if len(payload) > maxDatagramSize {
		return fmt.Errorf("datagram too large: %d bytes (max %d)", len(payload), maxDatagramSize)
	}

	deadline := time.Time{}

	if ctxDeadline, ok := c.ctx.Deadline(); ok {
		deadline = ctxDeadline
	}

	if c.timeout > 0 {
		timeoutDeadline := time.Now().Add(c.timeout)

		if deadline.IsZero() || timeoutDeadline.Before(deadline) {
			deadline = timeoutDeadline
		}
	}

	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		if ctxErr := c.ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		return fmt.Errorf("set write deadline: %w", err)
	}

	n, err := c.conn.Write(payload)
	if err != nil {
		if ctxErr := c.ctx.Err(); ctxErr != nil {
			return ctxErr
		}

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
	c.cancel()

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
