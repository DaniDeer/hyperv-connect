package relay

import (
	"context"
	"net/netip"
)

// DatagramConnection represents an independent UDP communication flow.
//
// Implementations must:
//   - Preserve datagram boundaries.
//   - Support best-effort delivery without stream semantics.
//   - Support one concurrent reader and one concurrent writer.
//   - Support Close concurrently with pending I/O.
//   - Respect context cancellation.
//   - Release owned resources when the flow terminates.
//
// Flow admission, resource limits and idle expiration are managed
// by the owning runtime or relay.
type DatagramConnection interface {
	// Read receives exactly one complete datagram.
	//
	// A zero-length payload is a valid datagram.
	// The returned slice is valid until the next Read call.
	//
	// Read returns an error on cancellation, timeout,
	// resource exhaustion or connection closure.
	Read() ([]byte, error)

	// Write sends exactly one complete datagram.
	//
	// A zero-length payload is valid.
	// Datagram size limits depend on the supported address family
	// and transport configuration.
	//
	// Successful Write does not guarantee remote delivery.
	Write(payload []byte) error

	// Close terminates the flow, cancels its context,
	// interrupts pending I/O and releases owned resources.
	//
	// Close is idempotent and safe for concurrent use.
	Close() error

	// Context returns the flow-owned context.
	//
	// The context is cancelled on flow closure,
	// flow expiration or parent cancellation.
	Context() context.Context

	// LocalAddr returns the local address of the flow.
	LocalAddr() netip.AddrPort

	// RemoteAddr returns the remote destination of the flow.
	RemoteAddr() netip.AddrPort
}
