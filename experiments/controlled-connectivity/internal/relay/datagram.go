package relay

import (
	"context"
	"net/netip"
)

// DatagramConnection represents a connectionless UDP communication flow.
//
// Unlike Connection (stream-based), DatagramConnection preserves datagram
// boundaries and maintains independent flow state for each logical connection.
//
// Implementations must:
//   - Preserve datagram boundaries (each Read returns exactly one datagram)
//   - Handle best-effort delivery (datagrams may be lost, reordered)
//   - Manage flow state implicitly (no explicit close, timeout-based cleanup)
//   - Respect context cancellation
//
// DatagramConnection is NOT thread-safe. Concurrent calls to Read/Write
// must be synchronized by the caller.
type DatagramConnection interface {
	// Read receives one datagram from the connection.
	//
	// Returns the datagram payload. Each call returns exactly one datagram
	// (never partial, never merged). Returns error on:
	//  - Context cancellation
	//  - Timeout expiration
	//  - Resource exhaustion
	//  - Connection closed
	//
	// The returned slice is valid only until the next Read call.
	Read() ([]byte, error)

	// Write sends one datagram on the connection.
	//
	// Sends the entire payload as one datagram (never split, never merged).
	// Returns error on:
	//  - Context cancellation
	//  - Resource exhaustion
	//  - Connection closed
	//  - Datagram too large (> 65535 bytes)
	//
	// Write is best-effort. The datagram may be lost in transit.
	Write(payload []byte) error

	// Close terminates the datagram connection.
	//
	// Closes the connection and releases resources. After Close,
	// subsequent Read/Write calls will return errors.
	//
	// Close is idempotent and safe to call multiple times.
	Close() error

	// Context returns the context associated with this connection.
	//
	// The context is cancelled when:
	//  - The connection is closed
	//  - The flow timeout expires
	//  - Parent context is cancelled
	//
	// Callers should check context.Done() to detect flow termination.
	Context() context.Context

	// LocalAddr returns the local address (source IP:port) for this flow.
	LocalAddr() netip.AddrPort

	// RemoteAddr returns the remote address (destination IP:port) for this flow.
	RemoteAddr() netip.AddrPort
}
