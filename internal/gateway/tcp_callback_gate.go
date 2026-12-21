package gateway

import (
	"context"
	"sync"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

type tcpCallbackTicket struct {
	ctx     context.Context
	release func()
	started bool
}

// tcpCallbackGate accounts for asynchronous TCP forwarder
// callbacks before the upstream forwarder launches them.
//
// The pending request map mirrors the dispatch and completion
// boundaries of the pinned gVisor TCP forwarder. A successful
// HandlePacket for a new ID below the configured limit launches
// exactly one callback. Duplicate and saturated requests do not.
//
// This dependency contract must be requalified on gVisor updates.
type tcpCallbackGate struct {
	runtime *lifecycle.Runtime
	limit   int

	mu      sync.Mutex
	pending map[stack.TransportEndpointID]*tcpCallbackTicket
}

func newTCPCallbackGate(
	runtime *lifecycle.Runtime,
	limit int,
) *tcpCallbackGate {
	return &tcpCallbackGate{
		runtime: runtime,
		limit:   limit,
		pending: make(
			map[stack.TransportEndpointID]*tcpCallbackTicket,
		),
	}
}

// dispatch reserves runtime ownership before invoking the
// upstream asynchronous packet handler.
func (g *tcpCallbackGate) dispatch(
	id stack.TransportEndpointID,
	pkt *stack.PacketBuffer,
	handle func(stack.TransportEndpointID, *stack.PacketBuffer) bool,
) bool {
	ctx, release, err := g.runtime.Acquire()
	if err != nil {
		// Consume unmatched TCP traffic during shutdown
		// without creating additional upstream callbacks.
		return true
	}

	transferred := false

	defer func() {
		if !transferred {
			release()
		}
	}()

	g.mu.Lock()
	defer g.mu.Unlock()

	if ctx.Err() != nil {
		return true
	}

	// Preserve upstream duplicate and capacity handling,
	// including its packet validation and drop accounting.
	if _, exists := g.pending[id]; exists ||
		len(g.pending) >= g.limit {
		return handle(id, pkt)
	}

	g.pending[id] = &tcpCallbackTicket{
		ctx:     ctx,
		release: release,
	}

	if !handle(id, pkt) {
		delete(g.pending, id)
		return false
	}

	// Ownership now belongs to the scheduled callback,
	// even if that callback has not started running yet.
	transferred = true

	return true
}

// begin transfers the previously registered ticket to the
// callback. The dispatch lock synchronizes against callbacks
// scheduled before HandlePacket returns.
func (g *tcpCallbackGate) begin(
	id stack.TransportEndpointID,
) (context.Context, func()) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ticket, exists := g.pending[id]
	if !exists || ticket.started {
		panic("TCP forwarder callback admission invariant violated")
	}

	ticket.started = true

	return ticket.ctx, ticket.release
}

// complete synchronizes the upstream in-flight request
// removal with the corresponding local admission entry.
//
// Runtime ownership remains with the callback until its
// final resource cleanup and release.
func (g *tcpCallbackGate) complete(
	id stack.TransportEndpointID,
	complete func(),
) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ticket, exists := g.pending[id]
	if !exists || !ticket.started {
		panic("TCP forwarder callback completion invariant violated")
	}

	complete()
	delete(g.pending, id)
}
