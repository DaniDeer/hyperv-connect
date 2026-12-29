package verify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const guestNetworkTestInitial = `=== Native network probes: initial ===
[PASS] Local UDP echo
[PASS] Authorized TCP connections
[PASS] TCP policy rejection
[PASS] UDP policy rejection
[PASS] Authorized UDP DNS transfer
[PASS] UDP transfer after idle timeout on same socket
Sent datagrams: 4
Received datagrams: 4
Sent bytes: 120
Received bytes: 184
PASS: initial network probes completed.
`

const guestNetworkTestRecovered = `=== Native network probes: recovered ===
[PASS] Authorized TCP connections
[PASS] Authorized UDP DNS transfer
Sent datagrams: 1
Received datagrams: 1
Sent bytes: 30
Received bytes: 46
PASS: recovered network probes completed.
`

const guestNetworkTestCapacity = `=== Native network probes: capacity ===
[PASS] Guest external TCP and UDP capacity probes
[PASS] Guest local HTTP and DNS capacity probes
[PASS] Capacity attempts complete; host rejection and metric evidence is still required
PASS: capacity network probes completed.
`

const guestNetworkTestHold = `=== Native network probes: recovery hold ===
[PASS] Simultaneous TCP and UDP flows admitted
[PASS] Capacity telemetry interval completed
[PASS] Managed transport interruption verified
[PASS] Recovery hold sockets explicitly released
`

const guestNetworkTestRunID = "0123456789abcdef0123456789abcdef"

const guestNetworkTestDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

const guestNetworkTestShutdown = `=== Native network probes: shutdown ===
[PASS] Transport loss independently observed
[PASS] Owned sockets released
[PASS] Managed guest service stopped
Run ID: ` + guestNetworkTestRunID + `
Host console SHA256: ` + guestNetworkTestDigest + `
Sent datagrams: 3
Received datagrams: 3
Sent bytes: 90
Received bytes: 138
PASS: shutdown network probes completed.
`

func writeGuestNetworkTestEvidence(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "network.log")

	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestVerifyGuestNetworkEvidenceValid(t *testing.T) {
	tests := []struct {
		kind    guestNetworkKind
		content string
		want    guestNetworkObservation
	}{
		{
			kind:    guestNetworkInitial,
			content: guestNetworkTestInitial,
			want: guestNetworkObservation{
				counters: receipt.Counters{
					SentDatagrams:     4,
					ReceivedDatagrams: 4,
					SentBytes:         120,
					ReceivedBytes:     184,
				},
			},
		},
		{
			kind:    guestNetworkRecovered,
			content: guestNetworkTestRecovered,
			want: guestNetworkObservation{
				counters: receipt.Counters{
					SentDatagrams:     1,
					ReceivedDatagrams: 1,
					SentBytes:         30,
					ReceivedBytes:     46,
				},
			},
		},
		{kind: guestNetworkCapacity, content: guestNetworkTestCapacity},
		{kind: guestNetworkHold, content: guestNetworkTestHold},
		{
			kind:    guestNetworkShutdown,
			content: guestNetworkTestShutdown,
			want: guestNetworkObservation{
				completion: receipt.Receipt{
					Kind:          receipt.GuestAccepted,
					RunID:         guestNetworkTestRunID,
					ConsoleSHA256: guestNetworkTestDigest,
					Counters: receipt.Counters{
						SentDatagrams:     3,
						ReceivedDatagrams: 3,
						SentBytes:         90,
						ReceivedBytes:     138,
					},
				},
			},
		},
	}

	for _, tt := range tests {
		for _, content := range []string{
			tt.content,
			strings.ReplaceAll(tt.content, "\n", "\r\n"),
		} {
			value, err := verifyGuestNetworkEvidence(
				writeGuestNetworkTestEvidence(t, content),
				tt.kind,
			)

			if err != nil || value != tt.want {
				t.Fatalf("phase %d: observation = %+v, err = %v", tt.kind, value, err)
			}
		}
	}
}

func TestVerifyGuestNetworkEvidenceInvalid(t *testing.T) {
	tests := []struct {
		name    string
		kind    guestNetworkKind
		content string
	}{
		{
			"wrong phase",
			guestNetworkRecovered,
			guestNetworkTestInitial,
		},
		{
			"failed check",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "[PASS] TCP policy rejection", "[FAIL] TCP policy rejection", 1),
		},
		{
			"missing check",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "[PASS] UDP policy rejection\n", "", 1),
		},
		{
			"duplicate counter",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "Sent bytes: 120\n", "Sent bytes: 120\nSent bytes: 120\n", 1),
		},
		{
			"unbalanced datagrams",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "Received datagrams: 4", "Received datagrams: 3", 1),
		},
		{
			"wrong recovered count",
			guestNetworkRecovered,
			strings.ReplaceAll(guestNetworkTestRecovered, "datagrams: 1", "datagrams: 2"),
		},
		{
			"zero bytes",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "Sent bytes: 120", "Sent bytes: 0", 1),
		},
		{
			"negative bytes",
			guestNetworkInitial,
			strings.Replace(guestNetworkTestInitial, "Received bytes: 184", "Received bytes: -1", 1),
		},
		{
			"capacity confirmation missing",
			guestNetworkCapacity,
			strings.Replace(guestNetworkTestCapacity, "PASS: capacity network probes completed.\n", "", 1),
		},
		{
			"hold release missing",
			guestNetworkHold,
			strings.Replace(guestNetworkTestHold, "[PASS] Recovery hold sockets explicitly released\n", "", 1),
		},
		{
			"zero run identity",
			guestNetworkShutdown,
			strings.Replace(guestNetworkTestShutdown, guestNetworkTestRunID, strings.Repeat("0", 32), 1),
		},
		{
			"invalid digest",
			guestNetworkShutdown,
			strings.Replace(guestNetworkTestShutdown, guestNetworkTestDigest, strings.Repeat("g", 64), 1),
		},
		{
			"shutdown counter mismatch",
			guestNetworkShutdown,
			strings.Replace(guestNetworkTestShutdown, "Received datagrams: 3", "Received datagrams: 2", 1),
		},
		{
			"unexpected trailing evidence",
			guestNetworkRecovered,
			guestNetworkTestRecovered + "[FAIL] Unexpected failure\n",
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
				t.Fatalf("invalid evidence = %+v, err = %v", value, err)
			}
		})
	}
}

func TestVerifyGuestNetworkEvidenceAcquisitionFailure(t *testing.T) {
	tests := []struct {
		path string
		want error
	}{
		{
			filepath.Join(t.TempDir(), "missing.log"),
			evidence.ErrEvidenceUnavailable,
		},
		{
			writeGuestNetworkTestEvidence(t, ""),
			evidence.ErrEmptyFinalSnapshot,
		},
		{
			writeGuestNetworkTestEvidence(t, strings.TrimSuffix(guestNetworkTestShutdown, "\n")),
			evidence.ErrIncompleteFinalSnapshot,
		},
	}

	for _, tt := range tests {
		value, err := verifyGuestNetworkEvidence(
			tt.path,
			guestNetworkShutdown,
		)

		if value != (guestNetworkObservation{}) ||
			!errors.Is(err, tt.want) {
			t.Fatalf("acquisition = %+v, err = %v, want %v", value, err, tt.want)
		}
	}
}

func TestVerifyGuestNetworkEvidenceInvalidKind(t *testing.T) {
	value, err := verifyGuestNetworkEvidence(
		writeGuestNetworkTestEvidence(t, guestNetworkTestInitial),
		guestNetworkKind(255),
	)

	if value != (guestNetworkObservation{}) ||
		!errors.Is(err, errInvalidGuestNetworkEvidence) {
		t.Fatalf("invalid phase = %+v, err = %v", value, err)
	}
}
