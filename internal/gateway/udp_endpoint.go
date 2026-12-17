package gateway

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"

	"github.com/DaniDeer/hyperv-connect/internal/relay"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
)

const maxIPv4UDPPayload = 65507

// guestUDPEndpoint adapts a gVisor UDP connection to the
// shared datagram connection contract.
type guestUDPEndpoint struct {
	conn   *gonet.UDPConn
	ctx    context.Context
	cancel context.CancelFunc

	local  netip.AddrPort
	remote netip.AddrPort

	readBuffer [65535]byte

	closeOnce sync.Once
	closeErr  error
}

var _ relay.DatagramConnection = (*guestUDPEndpoint)(nil)

func newGuestUDPEndpoint(
	parent context.Context,
	conn *gonet.UDPConn,
) (*guestUDPEndpoint, error) {
	if conn == nil {
		return nil, fmt.Errorf("guest UDP connection required")
	}

	if err := parent.Err(); err != nil {
		return nil, err
	}

	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local == nil {
		return nil, fmt.Errorf("invalid local UDP address")
	}

	remote, ok := conn.RemoteAddr().(*net.UDPAddr)
	if !ok || remote == nil {
		return nil, fmt.Errorf("invalid remote UDP address")
	}

	ctx, cancel := context.WithCancel(parent)

	endpoint := &guestUDPEndpoint{
		conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		local:  local.AddrPort(),
		remote: remote.AddrPort(),
	}

	// Cancellation must interrupt pending socket operations,
	// including cancellation before the relay starts.
	context.AfterFunc(ctx, func() {
		_ = endpoint.Close()
	})

	if err := ctx.Err(); err != nil {
		_ = endpoint.Close()
		return nil, err
	}

	return endpoint, nil
}

func (e *guestUDPEndpoint) Read() ([]byte, error) {
	if err := e.ctx.Err(); err != nil {
		return nil, err
	}

	n, err := e.conn.Read(e.readBuffer[:])
	if err != nil {
		if ctxErr := e.ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		return nil, err
	}

	if n > maxIPv4UDPPayload {
		return nil, fmt.Errorf("invalid IPv4 UDP payload size: %d", n)
	}

	if err := e.ctx.Err(); err != nil {
		return nil, err
	}

	return e.readBuffer[:n], nil
}

func (e *guestUDPEndpoint) Write(payload []byte) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}

	if len(payload) > maxIPv4UDPPayload {
		return fmt.Errorf(
			"IPv4 UDP payload too large: %d bytes",
			len(payload),
		)
	}

	n, err := e.conn.Write(payload)
	if err != nil {
		if ctxErr := e.ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		return err
	}

	if n != len(payload) {
		return fmt.Errorf(
			"partial UDP write: %d of %d bytes",
			n,
			len(payload),
		)
	}

	return nil
}

func (e *guestUDPEndpoint) Close() error {
	e.closeOnce.Do(func() {
		e.cancel()
		e.closeErr = e.conn.Close()
	})

	return e.closeErr
}

func (e *guestUDPEndpoint) Context() context.Context {
	return e.ctx
}

func (e *guestUDPEndpoint) LocalAddr() netip.AddrPort {
	return e.local
}

func (e *guestUDPEndpoint) RemoteAddr() netip.AddrPort {
	return e.remote
}
