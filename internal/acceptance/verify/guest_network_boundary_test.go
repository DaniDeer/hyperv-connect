package verify

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestVerifyGuestNetworkEvidenceBoundaryMaximumCounters(t *testing.T) {
	content := strings.ReplaceAll(
		guestNetworkTestInitial,
		"Sent bytes: 120",
		"Sent bytes: 9223372036854775807",
	)

	content = strings.ReplaceAll(
		content,
		"Received bytes: 184",
		"Received bytes: 9223372036854775807",
	)

	value, err := verifyGuestNetworkEvidence(
		writeGuestNetworkTestEvidence(t, content),
		guestNetworkInitial,
	)

	want := receipt.Counters{
		SentDatagrams:     4,
		ReceivedDatagrams: 4,
		SentBytes:         math.MaxInt64,
		ReceivedBytes:     math.MaxInt64,
	}

	if err != nil || value.counters != want ||
		value.completion != (receipt.Receipt{}) {
		t.Fatalf("maximum counters = %+v, err = %v", value, err)
	}
}

func TestVerifyGuestNetworkEvidenceBoundaryCounterEncoding(t *testing.T) {
	for _, raw := range []string{
		"9223372036854775808",
		"0120",
		"+120",
		"120 ",
		" 120",
		"120.0",
		"1e2",
		"120\t",
		"",
	} {
		t.Run(raw, func(t *testing.T) {
			content := strings.Replace(
				guestNetworkTestInitial,
				"Sent bytes: 120\n",
				"Sent bytes: "+raw+"\n",
				1,
			)

			value, err := verifyGuestNetworkEvidence(
				writeGuestNetworkTestEvidence(t, content),
				guestNetworkInitial,
			)

			if value != (guestNetworkObservation{}) ||
				!errors.Is(err, errInvalidGuestNetworkEvidence) {
				t.Fatalf("noncanonical counter accepted: %+v, %v", value, err)
			}
		})
	}
}

func TestVerifyGuestNetworkEvidenceBoundaryStructure(t *testing.T) {
	tests := []struct {
		name    string
		kind    guestNetworkKind
		content string
	}{
		{
			"reordered counters",
			guestNetworkInitial,
			strings.Replace(
				guestNetworkTestInitial,
				"Sent bytes: 120\nReceived bytes: 184\n",
				"Received bytes: 184\nSent bytes: 120\n",
				1,
			),
		},
		{
			"missing counter delimiter",
			guestNetworkInitial,
			strings.Replace(
				guestNetworkTestInitial,
				"Received bytes: 184\n",
				"Received bytes: 184",
				1,
			),
		},
		{
			"control character",
			guestNetworkRecovered,
			strings.Replace(
				guestNetworkTestRecovered,
				"Sent bytes: 30",
				"Sent bytes: 30\x00",
				1,
			),
		},
		{
			"extra capacity content",
			guestNetworkCapacity,
			guestNetworkTestCapacity + "\n",
		},
		{
			"extra hold content",
			guestNetworkHold,
			guestNetworkTestHold + "unexpected\n",
		},
		{
			"shutdown missing identity",
			guestNetworkShutdown,
			strings.Replace(
				guestNetworkTestShutdown,
				"Run ID: "+guestNetworkTestRunID+"\n",
				"",
				1,
			),
		},
		{
			"shutdown invalid identity label",
			guestNetworkShutdown,
			strings.Replace(
				guestNetworkTestShutdown,
				"Run ID: ",
				"Run-ID: ",
				1,
			),
		},
		{
			"shutdown uppercase digest",
			guestNetworkShutdown,
			strings.Replace(
				guestNetworkTestShutdown,
				guestNetworkTestDigest,
				strings.ToUpper(guestNetworkTestDigest),
				1,
			),
		},
		{
			"shutdown invalid counter",
			guestNetworkShutdown,
			strings.Replace(
				guestNetworkTestShutdown,
				"Sent bytes: 90",
				"Sent bytes: +90",
				1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := verifyGuestNetworkEvidence(
				writeGuestNetworkTestEvidence(t, tt.content),
				tt.kind,
			)

			if value != (guestNetworkObservation{}) ||
				!errors.Is(err, errInvalidGuestNetworkEvidence) {
				t.Fatalf("invalid structure accepted: %+v, %v", value, err)
			}
		})
	}
}

func TestVerifyGuestNetworkEvidenceBoundaryShutdownCounters(t *testing.T) {
	content := strings.ReplaceAll(
		guestNetworkTestShutdown,
		"datagrams: 3",
		"datagrams: 9223372036854775807",
	)

	value, err := verifyGuestNetworkEvidence(
		writeGuestNetworkTestEvidence(t, content),
		guestNetworkShutdown,
	)

	if err != nil ||
		value.completion.Counters.SentDatagrams != math.MaxInt64 ||
		value.completion.Counters.ReceivedDatagrams != math.MaxInt64 ||
		value.counters != (receipt.Counters{}) {
		t.Fatalf("shutdown counter boundary = %+v, err = %v", value, err)
	}
}

func TestVerifyGuestNetworkEvidenceBoundaryOversized(t *testing.T) {
	content := strings.Repeat("x", 4096) + "\n"

	value, err := verifyGuestNetworkEvidence(
		writeGuestNetworkTestEvidence(t, content),
		guestNetworkInitial,
	)

	if value != (guestNetworkObservation{}) ||
		!errors.Is(err, evidence.ErrInvalidSnapshotSize) {
		t.Fatalf("oversized report accepted: %+v, %v", value, err)
	}
}

func TestVerifyGuestNetworkEvidenceBoundaryInvalidKindPrecedence(t *testing.T) {
	value, err := verifyGuestNetworkEvidence(
		filepath.Join(t.TempDir(), "missing.log"),
		guestNetworkKind(0),
	)

	if value != (guestNetworkObservation{}) ||
		!errors.Is(err, errInvalidGuestNetworkEvidence) {
		t.Fatalf("invalid phase accepted: %+v, %v", value, err)
	}
}
