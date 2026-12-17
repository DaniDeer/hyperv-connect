package externalrelay

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
	"github.com/DaniDeer/hyperv-connect/internal/transport"
)

// ErrDatagramConnect identifies native UDP connection failures.
var ErrDatagramConnect = errors.New("UDP connection failed")

// ServeDatagramRelay connects an authorized guest datagram
// flow to its native destination and relays traffic in both
// directions.
func ServeDatagramRelay(
	ctx context.Context,
	guest relay.DatagramConnection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
	idleTimeout time.Duration,
) (relay.DatagramResult, error) {
	return ServeObservedDatagramRelay(
		ctx,
		guest,
		destination,
		p,
		t,
		idleTimeout,
		nil,
	)
}

// ServeObservedDatagramRelay optionally instruments native
// connection establishment without changing authorization
// or datagram forwarding behavior.
func ServeObservedDatagramRelay(
	ctx context.Context,
	guest relay.DatagramConnection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
	idleTimeout time.Duration,
	flow *observability.Flow,
) (result relay.DatagramResult, returnErr error) {

	if guest == nil {
		return result, fmt.Errorf("guest datagram endpoint required")
	}

	transferred := false

	defer func() {
		if !transferred {
			returnErr = errors.Join(returnErr, guest.Close())
		}
	}()

	if err := ctx.Err(); err != nil {
		return result, err
	}

	if t == nil {
		return result, fmt.Errorf("UDP transport required")
	}

	if idleTimeout <= 0 {
		return result, fmt.Errorf("positive UDP idle timeout required")
	}

	if !destination.IsValid() ||
		!destination.Addr().Is4() ||
		destination.Addr().IsUnspecified() ||
		destination.Port() == 0 {
		return result, fmt.Errorf("invalid UDP destination: %s", destination)
	}

	// Defense in depth: enforce destination authorization
	// at the external transport boundary.
	if !p.AllowsUDP(destination) {
		return result, fmt.Errorf("UDP destination denied: %s", destination)
	}

	started := time.Now()

	native, err := t.ConnectUDP(ctx, destination)

	duration := time.Since(started)

	if flow != nil {
		var connectErr error

		switch {
		case err != nil:
			connectErr = errors.Join(ErrDatagramConnect, err)
		case native == nil:
			connectErr = ErrDatagramConnect
		}

		flow.Connected(
			ClassifyOutcome(ctx, connectErr),
			duration,
		)
	}

	if err != nil {
		if native != nil {
			err = errors.Join(err, native.Close())
		}

		return result, fmt.Errorf("%w: %w", ErrDatagramConnect, err)
	}

	if native == nil {
		return result, fmt.Errorf("%w: transport returned no connection", ErrDatagramConnect)
	}

	// The relay now owns both endpoints and their final cleanup.
	transferred = true

	return relay.RelayDatagrams(
		ctx,
		guest,
		native,
		idleTimeout,
	)
}
