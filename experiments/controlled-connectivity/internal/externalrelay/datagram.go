package externalrelay

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"controlled-connectivity/internal/observability"
	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
	"controlled-connectivity/internal/transport"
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
) (relay.DatagramResult, error) {
	var result relay.DatagramResult

	if guest == nil {
		return result, fmt.Errorf("guest datagram endpoint required")
	}

	defer guest.Close()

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
			_ = native.Close()
		}

		return result, fmt.Errorf("%w: %w", ErrDatagramConnect, err)
	}

	if native == nil {
		return result, fmt.Errorf("%w: transport returned no connection", ErrDatagramConnect)
	}

	defer native.Close()

	return relay.RelayDatagrams(
		ctx,
		guest,
		native,
		idleTimeout,
	)
}
