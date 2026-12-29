package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestGatewayHTTPSuccessfulCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := probeGatewayHTTPWith(
		ctx,
		gatewayHTTPTestSettings(),
		func(
			context.Context,
			netip.Addr,
			netip.AddrPort,
		) error {
			cancel()

			return nil
		},
	)

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled successful HTTP response: %v", err)
	}
}

func TestGatewayHTTPNativeExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	err := ProbeGatewayHTTP(ctx, gatewayHTTPTestSettings())

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired native HTTP context: %v", err)
	}
}

func TestGatewayHTTPLateSuccessfulResponse(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		100*time.Millisecond,
	)
	defer cancel()

	err := probeGatewayHTTPWith(
		ctx,
		gatewayHTTPTestSettings(),
		func(
			execution context.Context,
			_ netip.Addr,
			_ netip.AddrPort,
		) error {
			<-execution.Done()

			return nil
		},
	)

	if !errors.Is(err, errGatewayHTTPUnavailable) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late successful HTTP response: %v", err)
	}
}
