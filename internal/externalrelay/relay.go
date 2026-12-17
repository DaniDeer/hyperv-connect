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

// ErrStreamConnect identifies native TCP connection failures.
var ErrStreamConnect = errors.New("TCP connection failed")

// ServeRelay connects an authorized guest stream
// through the configured external transport.
func ServeRelay(
	ctx context.Context,
	guest relay.Connection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
) (relay.Result, error) {
	return ServeRelayWithIdleTimeout(
		ctx,
		guest,
		destination,
		p,
		t,
		0,
	)
}

// ServeRelayWithIdleTimeout connects an authorized guest stream
// through the configured external transport.
//
// A zero idle timeout disables inactivity monitoring.
// Connection ownership is transferred to the relay after
// successful transport initialization.
func ServeRelayWithIdleTimeout(
	ctx context.Context,
	guest relay.Connection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
	idleTimeout time.Duration,
) (relay.Result, error) {
	return ServeObservedRelay(
		ctx,
		guest,
		destination,
		p,
		t,
		idleTimeout,
		nil,
	)
}

// ServeObservedRelay optionally instruments native TCP
// connection establishment while preserving stream relay
// behavior and connection ownership.
func ServeObservedRelay(
	ctx context.Context,
	guest relay.Connection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
	idleTimeout time.Duration,
	flow *observability.Flow,
) (relay.Result, error) {
	var result relay.Result

	if err := ctx.Err(); err != nil {
		_ = guest.Close()
		return result, err
	}

	if idleTimeout < 0 {
		_ = guest.Close()
		return result, fmt.Errorf(
			"invalid idle timeout: %s",
			idleTimeout,
		)
	}

	if !p.AllowsTCP(destination) {
		_ = guest.Close()
		return result, fmt.Errorf(
			"external destination denied by policy: %s",
			destination,
		)
	}

	if t == nil {
		_ = guest.Close()
		return result, fmt.Errorf(
			"external transport unavailable",
		)
	}

	started := time.Now()

	target, err := t.ConnectTCP(ctx, destination)

	duration := time.Since(started)

	if flow != nil {
		var connectErr error

		switch {
		case err != nil:
			connectErr = errors.Join(ErrStreamConnect, err)
		case target == nil:
			connectErr = ErrStreamConnect
		}

		flow.Connected(
			ClassifyOutcome(ctx, connectErr),
			duration,
		)
	}
	if err != nil {
		_ = guest.Close()

		if target != nil {
			_ = target.Close()
		}

		return result, fmt.Errorf(
			"external transport connection to %s: %w: %w",
			destination,
			ErrStreamConnect,
			err,
		)
	}

	if target == nil {
		_ = guest.Close()
		return result, fmt.Errorf(
			"external transport returned nil connection for %s: %w",
			destination,
			ErrStreamConnect,
		)
	}

	result, err = relay.RelayWithIdleTimeout(
		ctx,
		guest,
		target,
		idleTimeout,
	)

	return result, err
}
