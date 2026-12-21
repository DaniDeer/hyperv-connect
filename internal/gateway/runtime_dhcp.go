package gateway

import (
	"context"
	"fmt"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

// newDHCPPool creates an address pool for an isolated VM network.
func newDHCPPool() (*tap.IPPool, error) {
	pool, err := tap.NewIPPool(subnet)
	if err != nil {
		return nil, fmt.Errorf("create DHCP pool: %w", err)
	}

	if err := pool.Reserve(gatewayIP, gatewayMAC); err != nil {
		return nil, fmt.Errorf("reserve gateway address: %w", err)
	}

	if err := pool.Reserve(
		"192.168.127.255",
		"reserved-broadcast",
	); err != nil {
		return nil, fmt.Errorf("reserve broadcast address: %w", err)
	}

	return pool, nil
}

// newDHCPConnection creates a broadcast-enabled socket
// inside the isolated guest network stack.
func newDHCPConnection(s *stack.Stack) (*gonet.UDPConn, error) {
	var queue waiter.Queue

	endpoint, err := s.NewEndpoint(
		udp.ProtocolNumber,
		ipv4.ProtocolNumber,
		&queue,
	)
	if err != nil {
		return nil, fmt.Errorf("create DHCP endpoint: %s", err)
	}

	endpoint.SocketOptions().SetBroadcast(true)

	if err := endpoint.Bind(tcpip.FullAddress{
		NIC:  nicID,
		Port: dhcpServerPort,
	}); err != nil {
		endpoint.Close()
		return nil, fmt.Errorf("bind DHCP endpoint: %s", err)
	}

	return gonet.NewUDPConn(&queue, endpoint), nil
}

// startDHCP starts the DHCP service for the isolated VM network.
func (r *Runtime) startDHCP() error {
	pool, err := newDHCPPool()
	if err != nil {
		return err
	}

	conn, err := newDHCPConnection(r.stack)
	if err != nil {
		return err
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = conn.Close()
	})

	logger := r.serviceLogger("dhcp", "udp")

	service := &dhcpService{
		conn:   conn,
		pool:   pool,
		logger: logger,
	}

	r.startServiceWorker(logger, func() error {
		return service.serve(r.lifecycle.Context())
	})

	return nil
}
