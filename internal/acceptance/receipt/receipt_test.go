package receipt

import (
	"errors"
	"strings"
	"testing"
)

const (
	testRunID = "0123456789abcdef0123456789abcdef"
	testHash  = "0123456789abcdef0123456789abcdef" +
		"0123456789abcdef0123456789abcdef"
)

type receiptCase struct {
	name string
	line string
	want Receipt
}

func validReceipts() []receiptCase {
	return []receiptCase{
		{
			name: "authorization",
			line: "HVC1 SHUTDOWN-AUTHORIZED " + testRunID,
			want: Receipt{
				Kind:  ShutdownAuthorized,
				RunID: testRunID,
			},
		},
		{
			name: "readiness",
			line: "HVC1 SHUTDOWN-READY " + testRunID + " 1 1 33 123",
			want: Receipt{
				Kind:     ShutdownReady,
				RunID:    testRunID,
				Counters: Counters{1, 1, 33, 123},
			},
		},
		{
			name: "host stopped",
			line: "HVC1 HOST-STOPPED " + testRunID + " " + testHash,
			want: Receipt{
				Kind:          HostStopped,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
			},
		},
		{
			name: "guest accepted",
			line: "HVC1 GUEST-ACCEPTED " + testRunID +
				" " + testHash + " 3 3 99 369",
			want: Receipt{
				Kind:          GuestAccepted,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
				Counters:      Counters{3, 3, 99, 369},
			},
		},
	}
}

func TestParseCanonicalReceipts(t *testing.T) {
	for _, test := range validReceipts() {
		t.Run(test.name, func(t *testing.T) {
			got, err := Parse(test.line)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestEncodeCanonicalReceipts(t *testing.T) {
	for _, test := range validReceipts() {
		t.Run(test.name, func(t *testing.T) {
			got, err := Encode(test.want)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.line {
				t.Fatalf("got %q, want %q", got, test.line)
			}
		})
	}
}

func TestReceiptRoundTrip(t *testing.T) {
	for _, test := range validReceipts() {
		t.Run(test.name, func(t *testing.T) {
			line, err := Encode(test.want)
			if err != nil {
				t.Fatal(err)
			}

			got, err := Parse(line)
			if err != nil {
				t.Fatal(err)
			}

			if got != test.want {
				t.Fatal("round-trip changed the receipt")
			}
		})
	}
}

func TestParseRejectsInvalidReceipts(t *testing.T) {
	authorized := "HVC1 SHUTDOWN-AUTHORIZED " + testRunID
	ready := "HVC1 SHUTDOWN-READY " + testRunID
	stopped := "HVC1 HOST-STOPPED " + testRunID
	accepted := "HVC1 GUEST-ACCEPTED " + testRunID + " " + testHash

	tests := []struct {
		name string
		line string
	}{
		{"empty", ""},
		{"unknown version", "HVC2 SHUTDOWN-AUTHORIZED " + testRunID},
		{"unknown kind", "HVC1 UNKNOWN " + testRunID},
		{"lowercase kind", "HVC1 shutdown-authorized " + testRunID},
		{"missing run identifier", "HVC1 SHUTDOWN-AUTHORIZED"},
		{"short run identifier", "HVC1 SHUTDOWN-AUTHORIZED abcdef"},
		{"uppercase run identifier", "HVC1 SHUTDOWN-AUTHORIZED " + strings.ToUpper(testRunID)},
		{"nonhex run identifier", "HVC1 SHUTDOWN-AUTHORIZED " + strings.Repeat("z", 32)},
		{"zero run identifier", "HVC1 SHUTDOWN-AUTHORIZED " + strings.Repeat("0", 32)},
		{"leading space", " " + authorized},
		{"trailing space", authorized + " "},
		{"double separator", strings.Replace(authorized, " ", "  ", 1)},
		{"tab separator", strings.Replace(authorized, " ", "\t", 1)},
		{"newline", authorized + "\n"},
		{"carriage return", authorized + "\r"},
		{"null byte", authorized + "\x00"},
		{"extra authorization field", authorized + " 1"},
		{"missing readiness fields", ready + " 1 1 33"},
		{"extra readiness field", ready + " 1 1 33 123 1"},
		{"negative counter", ready + " 1 1 -33 123"},
		{"zero counter", ready + " 1 1 0 123"},
		{"leading zero", ready + " 01 1 33 123"},
		{"plus sign", ready + " +1 1 33 123"},
		{"nondecimal counter", ready + " 1 1 0xff 123"},
		{"counter overflow", ready + " 1 1 9223372036854775808 123"},
		{"multiple readiness exchanges", ready + " 2 2 66 246"},
		{"unequal readiness counters", ready + " 1 2 33 246"},
		{"missing host hash", stopped},
		{"short host hash", stopped + " abcdef"},
		{"uppercase host hash", stopped + " " + strings.ToUpper(testHash)},
		{"nonhex host hash", stopped + " " + strings.Repeat("z", 64)},
		{"extra host field", stopped + " " + testHash + " 0"},
		{"missing guest counters", accepted},
		{"unequal guest counters", accepted + " 3 2 99 246"},
		{"missing guest hash", "HVC1 GUEST-ACCEPTED " + testRunID + " 3 3 99 369"},
		{"oversized input", strings.Repeat("x", MaxLineBytes+1)},
		{"private input", authorized + " private-input-canary"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Parse(test.line)

			if !errors.Is(err, ErrInvalidReceipt) {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != (Receipt{}) {
				t.Fatal("invalid input returned a partial receipt")
			}

			if strings.Contains(err.Error(), "private-input-canary") {
				t.Fatal("error exposed untrusted input")
			}
		})
	}
}

func TestEncodeRejectsInvalidReceipts(t *testing.T) {
	tests := []struct {
		name    string
		receipt Receipt
	}{
		{"zero value", Receipt{}},
		{
			"unknown kind",
			Receipt{Kind: "UNKNOWN", RunID: testRunID},
		},
		{
			"invalid run identifier",
			Receipt{Kind: ShutdownAuthorized, RunID: "invalid"},
		},
		{
			"irrelevant authorization hash",
			Receipt{
				Kind:          ShutdownAuthorized,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
			},
		},
		{
			"irrelevant authorization counters",
			Receipt{
				Kind:     ShutdownAuthorized,
				RunID:    testRunID,
				Counters: Counters{1, 1, 33, 123},
			},
		},
		{
			"irrelevant readiness hash",
			Receipt{
				Kind:          ShutdownReady,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
				Counters:      Counters{1, 1, 33, 123},
			},
		},
		{
			"invalid readiness counters",
			Receipt{
				Kind:     ShutdownReady,
				RunID:    testRunID,
				Counters: Counters{2, 2, 66, 246},
			},
		},
		{
			"missing host hash",
			Receipt{Kind: HostStopped, RunID: testRunID},
		},
		{
			"irrelevant host counters",
			Receipt{
				Kind:          HostStopped,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
				Counters:      Counters{1, 1, 33, 123},
			},
		},
		{
			"missing guest counters",
			Receipt{
				Kind:          GuestAccepted,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
			},
		},
		{
			"negative guest bytes",
			Receipt{
				Kind:          GuestAccepted,
				RunID:         testRunID,
				ConsoleSHA256: testHash,
				Counters:      Counters{1, 1, -33, 123},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Encode(test.receipt)
			if !errors.Is(err, ErrInvalidReceipt) {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != "" {
				t.Fatal("invalid receipt produced serialized output")
			}
		})
	}
}

func TestReceiptCounterUpperBoundary(t *testing.T) {
	const maximum = int64(1<<63 - 1)

	want := Receipt{
		Kind:          GuestAccepted,
		RunID:         testRunID,
		ConsoleSHA256: testHash,
		Counters: Counters{
			maximum,
			maximum,
			maximum,
			maximum,
		},
	}

	line, err := Encode(want)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Parse(line)
	if err != nil {
		t.Fatal(err)
	}

	if got != want {
		t.Fatal("signed 64-bit boundary was not preserved")
	}
}
