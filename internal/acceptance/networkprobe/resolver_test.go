package networkprobe

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

const systemDNSProbeTestName = "gateway.hyperv-connect.test"

var errSystemDNSProbeTestFailure = errors.New("system resolver lookup failed")

type systemDNSProbeTestFixture struct {
	t        *testing.T
	expected netip.Addr
	answers  []netip.Addr
	err      error
	calls    int
}

func newSystemDNSProbeTestFixture(t *testing.T) *systemDNSProbeTestFixture {
	t.Helper()

	address := netip.MustParseAddr("192.0.2.1")

	return &systemDNSProbeTestFixture{
		t:        t,
		expected: address,
		answers:  []netip.Addr{address},
	}
}

func (f *systemDNSProbeTestFixture) lookup(
	ctx context.Context,
	network string,
	name string,
) ([]netip.Addr, error) {
	f.calls++

	if network != "ip4" {
		f.t.Errorf("resolver network = %q", network)
	}

	if name != systemDNSProbeTestName+"." {
		f.t.Errorf("resolver name = %q", name)
	}

	deadline, ok := ctx.Deadline()

	if !ok || time.Until(deadline) > 5*time.Second {
		f.t.Error("unbounded resolver lookup")
	}

	return f.answers, f.err
}

func (f *systemDNSProbeTestFixture) run(ctx context.Context) error {
	return probeSystemDNSWith(
		ctx,
		systemDNSProbeTestName,
		f.expected,
		f.lookup,
	)
}

func TestSystemDNSProbeTimeoutContract(t *testing.T) {
	if systemDNSProbeTimeout != 5*time.Second {
		t.Fatalf("resolver timeout = %v", systemDNSProbeTimeout)
	}
}

func TestSystemDNSProbeValid(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f.calls != 1 {
		t.Fatalf("resolver calls = %d", f.calls)
	}
}

func TestSystemDNSProbeMultipleAnswers(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	f.answers = []netip.Addr{
		netip.MustParseAddr("192.0.2.2"),
		f.expected,
		netip.MustParseAddr("192.0.2.3"),
	}

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f.calls != 1 {
		t.Fatalf("resolver calls = %d", f.calls)
	}
}

func TestSystemDNSProbeCanonicalName(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	err := probeSystemDNSWith(
		t.Context(),
		"Gateway.HyperV-Connect.Test.",
		f.expected,
		f.lookup,
	)

	if err != nil || f.calls != 1 {
		t.Fatalf("canonical name resolution: %v", err)
	}
}

func TestSystemDNSProbeMissingAnswer(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)
	f.answers = nil

	err := f.run(t.Context())

	if !errors.Is(err, errSystemDNSProbeFailed) || f.calls != 1 {
		t.Fatalf("missing answer error = %v", err)
	}
}

func TestSystemDNSProbeUnexpectedAnswer(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	f.answers = []netip.Addr{
		netip.MustParseAddr("192.0.2.2"),
	}

	err := f.run(t.Context())

	if !errors.Is(err, errSystemDNSProbeFailed) || f.calls != 1 {
		t.Fatalf("unexpected answer error = %v", err)
	}
}

func TestSystemDNSProbeLookupFailure(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	f.err = errSystemDNSProbeTestFailure

	err := f.run(t.Context())

	if !errors.Is(err, errSystemDNSProbeFailed) ||
		!errors.Is(err, errSystemDNSProbeTestFailure) ||
		f.calls != 1 {
		t.Fatalf("lookup failure = %v", err)
	}
}

func TestSystemDNSProbeInvalidAnswers(t *testing.T) {
	for _, address := range []netip.Addr{
		{},
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("0.0.0.0"),
		netip.MustParseAddr("224.0.0.1"),
	} {
		f := newSystemDNSProbeTestFixture(t)

		f.answers = []netip.Addr{f.expected, address}

		err := f.run(t.Context())

		if !errors.Is(err, errSystemDNSProbeFailed) || f.calls != 1 {
			t.Fatalf("invalid resolver answer %v: %v", address, err)
		}
	}
}

func TestSystemDNSProbeInvalidExpectation(t *testing.T) {
	for _, address := range []netip.Addr{
		{},
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("0.0.0.0"),
		netip.MustParseAddr("224.0.0.1"),
	} {
		f := newSystemDNSProbeTestFixture(t)
		f.expected = address

		err := f.run(t.Context())

		if !errors.Is(err, errInvalidDNSProbe) || f.calls != 0 {
			t.Fatalf("invalid expected address %v: %v", address, err)
		}
	}
}

func TestSystemDNSProbeInvalidName(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	for _, name := range []string{
		"",
		"invalid name",
		"example..test",
		"https://example.test",
		"-example.test",
	} {
		err := probeSystemDNSWith(
			t.Context(), name, f.expected, f.lookup,
		)

		if !errors.Is(err, errInvalidDNSProbe) || f.calls != 0 {
			t.Fatalf("invalid name %q: %v", name, err)
		}
	}
}

func TestSystemDNSProbeCancelled(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) || f.calls != 0 {
		t.Fatalf("cancelled lookup error = %v", err)
	}
}

func TestSystemDNSProbeParentDeadline(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	parentDeadline, _ := ctx.Deadline()

	calls := 0

	err := probeSystemDNSWith(
		ctx,
		systemDNSProbeTestName,
		f.expected,
		func(
			lookupCtx context.Context,
			network string,
			name string,
		) ([]netip.Addr, error) {
			calls++

			deadline, ok := lookupCtx.Deadline()

			if !ok || deadline.After(parentDeadline) {
				t.Error("parent deadline not preserved")
			}

			return f.lookup(lookupCtx, network, name)
		},
	)

	if err != nil || calls != 1 {
		t.Fatalf("parent deadline lookup: %v", err)
	}
}

func TestSystemDNSProbeCancellationDuringLookup(t *testing.T) {
	f := newSystemDNSProbeTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0

	err := probeSystemDNSWith(
		ctx,
		systemDNSProbeTestName,
		f.expected,
		func(
			context.Context,
			string,
			string,
		) ([]netip.Addr, error) {
			calls++
			cancel()

			return f.answers, nil
		},
	)

	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("late cancellation error = %v", err)
	}
}

func TestSystemDNSProbeInvalidDependencies(t *testing.T) {
	err := probeSystemDNSWith(
		t.Context(),
		systemDNSProbeTestName,
		netip.MustParseAddr("192.0.2.1"),
		nil,
	)

	if !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("invalid dependency error = %v", err)
	}
}
