package externalrelay

import (
	"context"
	"fmt"
	"log"
	"net/netip"
	"time"

	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
	"controlled-connectivity/internal/transport"
)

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

	target, err := t.ConnectTCP(ctx, destination)
	if err != nil {
		_ = guest.Close()

		if target != nil {
			_ = target.Close()
		}

		return result, fmt.Errorf(
			"external transport connection to %s: %w",
			destination,
			err,
		)
	}

	if target == nil {
		_ = guest.Close()
		return result, fmt.Errorf(
			"external transport returned nil connection for %s",
			destination,
		)
	}

	log.Printf(
		"External connection established: destination=%s",
		destination,
	)

	result, err = relay.RelayWithIdleTimeout(
		ctx,
		guest,
		target,
		idleTimeout,
	)

	if err != nil {
		log.Printf(
			"External relay failed: destination=%s error=%v",
			destination,
			err,
		)
	} else {
		log.Printf(
			"External relay completed: destination=%s",
			destination,
		)
	}

	return result, err
}
