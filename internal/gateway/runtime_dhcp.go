package gateway

import (
	"context"
	"fmt"

	"github.com/containers/gvisor-tap-vsock/pkg/services/dhcp"
	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/containers/gvisor-tap-vsock/pkg/types"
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

// startDHCP starts the DHCP service for the isolated VM network.
func (r *Runtime) startDHCP() error {
	pool, err := newDHCPPool()
	if err != nil {
		return err
	}

	configuration := &types.Configuration{
		MTU:               mtu,
		Subnet:            subnet,
		GatewayIP:         gatewayIP,
		GatewayMacAddress: gatewayMAC,
	}

	server, err := dhcp.New(
		configuration,
		r.stack,
		pool,
	)
	if err != nil {
		return fmt.Errorf("create DHCP server: %w", err)
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = server.Underlying.Close()
	})

	logger := r.serviceLogger("dhcp", "udp")

	r.startWorker(func() {
		logger.Info("service.started")

		err := server.Serve()

		logServiceTermination(
			logger,
			r.lifecycle.Context().Err() != nil,
			err,
		)
	})

	return nil
}
