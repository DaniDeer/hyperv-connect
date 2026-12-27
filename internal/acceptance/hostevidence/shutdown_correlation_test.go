package hostevidence

import (
	"errors"
	"math"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func shutdownCorrelationTestEvidence(
	t *testing.T,
) VerifiedHostShutdownEvidence {
	t.Helper()

	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	verified, err := VerifyHostShutdownEvidence(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
	)
	if err != nil {
		t.Fatalf("shutdown evidence qualification failed: %v", err)
	}

	return verified
}

func TestShutdownGuestCorrelationToleranceContract(t *testing.T) {
	if shutdownDatagramTolerance != 1 ||
		shutdownByteTolerance != 4096 {
		t.Fatal("shutdown counter tolerance contract changed")
	}
}

func TestShutdownGuestCorrelationValid(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	tests := []struct {
		name  string
		guest receipt.Counters
	}{
		{
			"exact_match",
			receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         29,
				ReceivedBytes:     120,
			},
		},
		{
			"upper_datagram_tolerance",
			receipt.Counters{
				SentDatagrams:     2,
				ReceivedDatagrams: 2,
				SentBytes:         29,
				ReceivedBytes:     120,
			},
		},
		{
			"upper_byte_tolerance",
			receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         29 + 4096,
				ReceivedBytes:     120 + 4096,
			},
		},
		{
			"different_directional_bytes",
			receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         20,
				ReceivedBytes:     1000,
			},
		},
		{
			"combined_tolerances",
			receipt.Counters{
				SentDatagrams:     2,
				ReceivedDatagrams: 2,
				SentBytes:         29 + 4096,
				ReceivedBytes:     120 + 4096,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := verified.CorrelateGuestCounters(tc.guest); err != nil {
				t.Fatalf("valid guest counters rejected: %v", err)
			}
		})
	}
}

func TestShutdownGuestCorrelationLowerTolerance(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	// Exercise arithmetic boundaries independently of the size of
	// the qualified runtime fixture.
	verified.probe = ShutdownProbeCounters{
		SentDatagrams:     3,
		ReceivedDatagrams: 2,
		SentBytes:         8192,
		ReceivedBytes:     12000,
	}

	guest := receipt.Counters{
		SentDatagrams:     2,
		ReceivedDatagrams: 2,
		SentBytes:         4096,
		ReceivedBytes:     7904,
	}

	if err := verified.CorrelateGuestCounters(guest); err != nil {
		t.Fatalf("lower tolerance boundary rejected: %v", err)
	}
}

func TestShutdownGuestCorrelationInvalid(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	valid := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         29,
		ReceivedBytes:     120,
	}

	tests := []struct {
		name   string
		change func(*receipt.Counters)
	}{
		{
			"excess_datagrams",
			func(g *receipt.Counters) {
				g.SentDatagrams = 3
				g.ReceivedDatagrams = 3
			},
		},
		{
			"excess_sent_bytes",
			func(g *receipt.Counters) {
				g.SentBytes += 4097
			},
		},
		{
			"excess_received_bytes",
			func(g *receipt.Counters) {
				g.ReceivedBytes += 4097
			},
		},
		{
			"unbalanced_guest_datagrams",
			func(g *receipt.Counters) {
				g.SentDatagrams = 2
			},
		},
		{
			"zero_sent_datagrams",
			func(g *receipt.Counters) {
				g.SentDatagrams = 0
			},
		},
		{
			"zero_received_datagrams",
			func(g *receipt.Counters) {
				g.ReceivedDatagrams = 0
			},
		},
		{
			"zero_sent_bytes",
			func(g *receipt.Counters) {
				g.SentBytes = 0
			},
		},
		{
			"zero_received_bytes",
			func(g *receipt.Counters) {
				g.ReceivedBytes = 0
			},
		},
		{
			"negative_datagrams",
			func(g *receipt.Counters) {
				g.SentDatagrams = -1
				g.ReceivedDatagrams = -1
			},
		},
		{
			"negative_sent_bytes",
			func(g *receipt.Counters) {
				g.SentBytes = -1
			},
		},
		{
			"minimum_signed_integer",
			func(g *receipt.Counters) {
				g.ReceivedBytes = math.MinInt64
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			guest := valid
			tc.change(&guest)

			err := verified.CorrelateGuestCounters(guest)

			if !errors.Is(err, errInvalidGuestCounterCorrelation) {
				t.Fatalf("invalid guest counters accepted: %v", err)
			}
		})
	}
}

func TestShutdownGuestCorrelationDirectionalDatagrams(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	verified.probe = ShutdownProbeCounters{
		SentDatagrams:     4,
		ReceivedDatagrams: 2,
		SentBytes:         128,
		ReceivedBytes:     256,
	}

	// Both directional differences are exactly one.
	guest := receipt.Counters{
		SentDatagrams:     3,
		ReceivedDatagrams: 3,
		SentBytes:         128,
		ReceivedBytes:     256,
	}

	if err := verified.CorrelateGuestCounters(guest); err != nil {
		t.Fatalf("directional datagram tolerance rejected: %v", err)
	}

	// The sent difference is now zero, but the received
	// difference exceeds its independent tolerance.
	guest.SentDatagrams = 4
	guest.ReceivedDatagrams = 4

	if err := verified.CorrelateGuestCounters(guest); !errors.Is(
		err, errInvalidGuestCounterCorrelation,
	) {
		t.Fatalf("excess received datagram difference accepted: %v", err)
	}
}

func TestShutdownGuestCorrelationExcessLowerDifference(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	verified.probe = ShutdownProbeCounters{
		SentDatagrams:     5,
		ReceivedDatagrams: 5,
		SentBytes:         8192,
		ReceivedBytes:     12000,
	}

	tests := []receipt.Counters{
		{
			SentDatagrams:     3,
			ReceivedDatagrams: 3,
			SentBytes:         8192,
			ReceivedBytes:     12000,
		},
		{
			SentDatagrams:     5,
			ReceivedDatagrams: 5,
			SentBytes:         4095,
			ReceivedBytes:     12000,
		},
		{
			SentDatagrams:     5,
			ReceivedDatagrams: 5,
			SentBytes:         8192,
			ReceivedBytes:     7903,
		},
	}

	for i, guest := range tests {
		if err := verified.CorrelateGuestCounters(guest); !errors.Is(
			err, errInvalidGuestCounterCorrelation,
		) {
			t.Fatalf("excess lower difference %d accepted: %v", i, err)
		}
	}
}

func TestShutdownGuestCorrelationIntegerBoundary(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	verified.probe = ShutdownProbeCounters{
		SentDatagrams:     math.MaxInt64,
		ReceivedDatagrams: math.MaxInt64,
		SentBytes:         math.MaxInt64,
		ReceivedBytes:     math.MaxInt64,
	}

	tests := []receipt.Counters{
		{
			SentDatagrams:     math.MaxInt64,
			ReceivedDatagrams: math.MaxInt64,
			SentBytes:         math.MaxInt64,
			ReceivedBytes:     math.MaxInt64,
		},
		{
			SentDatagrams:     math.MaxInt64 - 1,
			ReceivedDatagrams: math.MaxInt64 - 1,
			SentBytes:         math.MaxInt64 - 4096,
			ReceivedBytes:     math.MaxInt64 - 4096,
		},
	}

	for i, guest := range tests {
		if err := verified.CorrelateGuestCounters(guest); err != nil {
			t.Fatalf("integer boundary %d rejected: %v", i, err)
		}
	}

	verified.probe.SentBytes = math.MaxInt64 + 1

	if err := verified.CorrelateGuestCounters(tests[0]); !errors.Is(
		err, errInvalidGuestCounterCorrelation,
	) {
		t.Fatalf("invalid host integer boundary accepted: %v", err)
	}
}

func TestShutdownGuestCorrelationInvalidHostCounters(t *testing.T) {
	verified := shutdownCorrelationTestEvidence(t)

	guest := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         29,
		ReceivedBytes:     120,
	}

	tests := []ShutdownProbeCounters{
		{},
		{
			SentDatagrams:     0,
			ReceivedDatagrams: 1,
			SentBytes:         29,
			ReceivedBytes:     120,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 2,
			SentBytes:         29,
			ReceivedBytes:     120,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         0,
			ReceivedBytes:     120,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         29,
			ReceivedBytes:     0,
		},
	}

	for i, host := range tests {
		candidate := verified
		candidate.probe = host

		if err := candidate.CorrelateGuestCounters(guest); !errors.Is(
			err, errInvalidGuestCounterCorrelation,
		) {
			t.Fatalf("invalid host counters %d accepted: %v", i, err)
		}
	}
}

func TestShutdownGuestCorrelationZeroValue(t *testing.T) {
	var verified VerifiedHostShutdownEvidence

	guest := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         1,
		ReceivedBytes:     1,
	}

	if err := verified.CorrelateGuestCounters(guest); !errors.Is(
		err, errInvalidGuestCounterCorrelation,
	) {
		t.Fatalf("unqualified evidence accepted: %v", err)
	}
}
