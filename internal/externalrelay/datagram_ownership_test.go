package externalrelay

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

type ownershipDatagramEndpoint struct {
	*datagramAuthorizationEndpoint
	closeErr error
	closes   int
}

func (e *ownershipDatagramEndpoint) Close() error {
	e.closes++

	return errors.Join(
		e.datagramAuthorizationEndpoint.Close(),
		e.closeErr,
	)
}

func TestDatagramOwnershipBeforeConnect(t *testing.T) {
	expected := errors.New("injected guest close failure")

	guest := &ownershipDatagramEndpoint{
		datagramAuthorizationEndpoint: newDatagramAuthorizationEndpoint(),
		closeErr:                      expected,
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := ServeDatagramRelay(
		ctx,
		guest,
		netip.MustParseAddrPort("192.0.2.10:53"),
		policy.Policy{},
		nil,
		time.Second,
	)

	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, expected) {
		t.Fatalf("cleanup or cancellation error lost: %v", err)
	}

	if guest.closes != 1 {
		t.Fatalf("guest close count: %d", guest.closes)
	}
}

func TestDatagramOwnershipPartialConnect(t *testing.T) {
	const destination = "192.0.2.10:53"

	p, err := policy.NewWithUDP("", destination)
	if err != nil {
		t.Fatal(err)
	}

	connectErr := errors.New("injected connection failure")
	guestErr := errors.New("injected guest close failure")
	nativeErr := errors.New("injected native close failure")

	guest := &ownershipDatagramEndpoint{
		datagramAuthorizationEndpoint: newDatagramAuthorizationEndpoint(),
		closeErr:                      guestErr,
	}

	native := &ownershipDatagramEndpoint{
		datagramAuthorizationEndpoint: newDatagramAuthorizationEndpoint(),
		closeErr:                      nativeErr,
	}

	tr := &datagramAuthorizationTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.DatagramConnection, error) {
			return native, connectErr
		},
	}

	_, err = ServeDatagramRelay(
		context.Background(),
		guest,
		netip.MustParseAddrPort(destination),
		p,
		tr,
		time.Second,
	)

	for _, expected := range []error{
		ErrDatagramConnect,
		connectErr,
		guestErr,
		nativeErr,
	} {
		if !errors.Is(err, expected) {
			t.Fatalf("missing error %v in %v", expected, err)
		}
	}

	if guest.closes != 1 || native.closes != 1 {
		t.Fatalf(
			"unexpected close counts: guest=%d native=%d",
			guest.closes,
			native.closes,
		)
	}
}

func TestDatagramOwnershipAfterConnect(t *testing.T) {
	const destination = "192.0.2.10:53"

	p, err := policy.NewWithUDP("", destination)
	if err != nil {
		t.Fatal(err)
	}

	guestErr := errors.New("injected guest close failure")
	nativeErr := errors.New("injected native close failure")

	guest := &ownershipDatagramEndpoint{
		datagramAuthorizationEndpoint: newDatagramAuthorizationEndpoint(),
		closeErr:                      guestErr,
	}

	native := &ownershipDatagramEndpoint{
		datagramAuthorizationEndpoint: newDatagramAuthorizationEndpoint(),
		closeErr:                      nativeErr,
	}

	tr := &datagramAuthorizationTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.DatagramConnection, error) {
			return native, nil
		},
	}

	// The test endpoints return a terminal read error.
	// The relay must close both endpoints exactly once.
	_, err = ServeDatagramRelay(
		context.Background(),
		guest,
		netip.MustParseAddrPort(destination),
		p,
		tr,
		time.Second,
	)

	if !errors.Is(err, guestErr) ||
		!errors.Is(err, nativeErr) {
		t.Fatalf("relay cleanup error lost: %v", err)
	}

	if guest.closes != 1 || native.closes != 1 {
		t.Fatalf(
			"unexpected close counts: guest=%d native=%d",
			guest.closes,
			native.closes,
		)
	}
}
