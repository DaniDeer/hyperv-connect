package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestSystemDNSProbeExpiredDeadline(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(), time.Now().Add(-time.Second),
	)
	defer cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.DeadlineExceeded) || f.calls != 0 {
		t.Fatalf("expired resolver deadline: %v", err)
	}
}

func TestSystemDNSProbeDeadlineDuringLookup(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(), 20*time.Millisecond,
	)
	defer cancel()

	calls := 0

	err := probeSystemDNSWith(
		ctx,
		systemDNSProbeTestName,
		f.expected,
		func(
			lookupCtx context.Context,
			_ string,
			_ string,
		) ([]netip.Addr, error) {
			calls++

			<-lookupCtx.Done()

			return nil, lookupCtx.Err()
		},
	)

	if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("resolver deadline during lookup: %v", err)
	}
}

func TestSystemDNSProbeCancellationPreservesLookupError(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := probeSystemDNSWith(
		ctx,
		systemDNSProbeTestName,
		f.expected,
		func(
			context.Context,
			string,
			string,
		) ([]netip.Addr, error) {
			cancel()

			return nil, errSystemDNSProbeTestFailure
		},
	)

	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, errSystemDNSProbeTestFailure) {
		t.Fatalf("combined resolver failure = %v", err)
	}
}

func TestSystemDNSProbeNativeValidation(t *testing.T) {
	err := probeSystemDNS(
		t.Context(),
		"invalid name",
		netip.MustParseAddr("192.0.2.1"),
	)

	if !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("native resolver validation error = %v", err)
	}
}

func TestSystemDNSProbeDuplicateAnswers(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	f.answers = []netip.Addr{
		f.expected,
		f.expected,
	}

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f.calls != 1 {
		t.Fatalf("resolver calls = %d", f.calls)
	}
}
