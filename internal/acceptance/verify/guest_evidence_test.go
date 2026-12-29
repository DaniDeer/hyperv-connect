package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const guestEvidenceTestConnectivity = `TAP version 13
ok 1 - Guest interface exists
ok 2 - Expected guest IPv4 address
ok 3 - Default route through gateway
ok 4 - Local HTTP service
ok 5 - Local DNS over UDP
ok 6 - Local DNS over TCP
ok 7 - Default system resolver
ok 8 - Host DNS over UDP
ok 9 - Host DNS over TCP
ok 10 - Host DNS through system resolver
ok 11 - External TCP: no authorized endpoint configured # SKIP
ok 12 - Negative TCP policy: no test endpoint configured # SKIP
1..12
`

const guestEvidenceTestRecovery = `TAP version 13
1..3
ok 1 - Initial gateway connectivity
ok 2 - Transport interruption
ok 3 - Gateway recovery
# Recovery observation: 17 seconds
`

func writeGuestEvidenceTestBundle(
	t *testing.T,
	mode profile.Mode,
) string {
	t.Helper()

	directory := t.TempDir()

	files := map[string]string{
		"network-initial.log":   guestNetworkTestInitial,
		"guest.tap":             guestEvidenceTestConnectivity,
		"recovery.tap":          guestEvidenceTestRecovery,
		"network-recovered.log": guestNetworkTestRecovered,
		"guest-recovered.tap":   guestEvidenceTestConnectivity,
		"network-shutdown.log":  guestNetworkTestShutdown,
	}

	if mode == profile.ModeCapacity {
		files["network-capacity.log"] = guestNetworkTestCapacity
		files["network-hold.log"] = guestNetworkTestHold
	}

	for name, content := range files {
		err := os.WriteFile(
			filepath.Join(directory, name),
			[]byte(content),
			0600,
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	return directory
}

func expectedGuestEvidenceTestObservation() guestEvidenceObservation {
	return guestEvidenceObservation{
		initial: receipt.Counters{
			SentDatagrams:     4,
			ReceivedDatagrams: 4,
			SentBytes:         120,
			ReceivedBytes:     184,
		},
		recovered: receipt.Counters{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         30,
			ReceivedBytes:     46,
		},
		recoveryDuration: 17 * time.Second,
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
	}
}

func TestVerifyGuestEvidenceBundleValid(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard,
		profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			directory := writeGuestEvidenceTestBundle(t, mode)

			value, err := verifyGuestEvidence(directory, mode)

			if err != nil || value != expectedGuestEvidenceTestObservation() {
				t.Fatalf("guest bundle = %+v, err = %v", value, err)
			}
		})
	}
}

func TestVerifyGuestEvidenceBundleMissingReports(t *testing.T) {
	for _, name := range []string{
		"network-initial.log",
		"guest.tap",
		"network-capacity.log",
		"network-hold.log",
		"recovery.tap",
		"network-recovered.log",
		"guest-recovered.tap",
		"network-shutdown.log",
	} {
		t.Run(name, func(t *testing.T) {
			directory := writeGuestEvidenceTestBundle(
				t, profile.ModeCapacity,
			)

			if err := os.Remove(filepath.Join(directory, name)); err != nil {
				t.Fatal(err)
			}

			value, err := verifyGuestEvidence(
				directory, profile.ModeCapacity,
			)

			if value != (guestEvidenceObservation{}) ||
				!errors.Is(err, evidence.ErrEvidenceUnavailable) ||
				!strings.Contains(err.Error(), name) {
				t.Fatalf("missing report %s: observation = %+v, err = %v", name, value, err)
			}
		})
	}
}

func TestVerifyGuestEvidenceBundleInvalidReports(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			"network-initial.log",
			guestNetworkTestRecovered,
		},
		{
			"guest.tap",
			guestEvidenceTestRecovery,
		},
		{
			"network-capacity.log",
			guestNetworkTestHold,
		},
		{
			"network-hold.log",
			guestNetworkTestCapacity,
		},
		{
			"recovery.tap",
			strings.Replace(
				guestEvidenceTestRecovery,
				"17 seconds",
				"120 seconds",
				1,
			),
		},
		{
			"network-recovered.log",
			guestNetworkTestInitial,
		},
		{
			"guest-recovered.tap",
			guestEvidenceTestRecovery,
		},
		{
			"network-shutdown.log",
			strings.Replace(
				guestNetworkTestShutdown,
				"Received datagrams: 3",
				"Received datagrams: 2",
				1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			directory := writeGuestEvidenceTestBundle(
				t, profile.ModeCapacity,
			)

			err := os.WriteFile(
				filepath.Join(directory, tt.name),
				[]byte(tt.content),
				0600,
			)
			if err != nil {
				t.Fatal(err)
			}

			value, err := verifyGuestEvidence(
				directory, profile.ModeCapacity,
			)

			if value != (guestEvidenceObservation{}) ||
				err == nil ||
				!strings.Contains(err.Error(), tt.name) {
				t.Fatalf("invalid report %s: observation = %+v, err = %v", tt.name, value, err)
			}
		})
	}
}

func TestVerifyGuestEvidenceBundleInvalidContract(t *testing.T) {
	for _, directory := range []string{"", "relative"} {
		value, err := verifyGuestEvidence(
			directory, profile.ModeStandard,
		)

		if value != (guestEvidenceObservation{}) ||
			!errors.Is(err, errInvalidGuestEvidenceBundle) {
			t.Fatalf("invalid directory accepted: %+v, %v", value, err)
		}
	}

	value, err := verifyGuestEvidence(
		t.TempDir(),
		profile.Mode("unsupported"),
	)

	if value != (guestEvidenceObservation{}) ||
		!errors.Is(err, errInvalidGuestEvidenceBundle) {
		t.Fatalf("invalid mode accepted: %+v, %v", value, err)
	}
}

func guestEvidenceTestConsoleDigest(t *testing.T) [sha256.Size]byte {
	t.Helper()

	var digest [sha256.Size]byte

	if _, err := hex.Decode(
		digest[:],
		[]byte(guestNetworkTestDigest),
	); err != nil {
		t.Fatal(err)
	}

	return digest
}

func TestCorrelateGuestShutdownConsoleValid(t *testing.T) {
	completion := expectedGuestEvidenceTestObservation().completion
	digest := guestEvidenceTestConsoleDigest(t)

	if err := correlateGuestShutdownConsole(completion, digest); err != nil {
		t.Fatalf("matching shutdown evidence rejected: %v", err)
	}
}

func TestCorrelateGuestShutdownConsoleMismatch(t *testing.T) {
	completion := expectedGuestEvidenceTestObservation().completion
	digest := guestEvidenceTestConsoleDigest(t)

	digest[sha256.Size-1] ^= 1

	if err := correlateGuestShutdownConsole(completion, digest); !errors.Is(
		err, receipt.ErrReceiptMismatch,
	) {
		t.Fatalf("digest mismatch not detected: %v", err)
	}
}

func TestCorrelateGuestShutdownConsoleInvalidReceipt(t *testing.T) {
	completion := expectedGuestEvidenceTestObservation().completion
	digest := guestEvidenceTestConsoleDigest(t)

	invalidRun := completion
	invalidRun.RunID = strings.Repeat("0", 32)

	invalidCounters := completion
	invalidCounters.Counters.ReceivedBytes = 0

	for _, value := range []receipt.Receipt{
		{},
		invalidRun,
		invalidCounters,
		{
			Kind:          receipt.HostStopped,
			RunID:         completion.RunID,
			ConsoleSHA256: completion.ConsoleSHA256,
		},
	} {
		if err := correlateGuestShutdownConsole(value, digest); !errors.Is(
			err, receipt.ErrInvalidReceipt,
		) {
			t.Fatalf("invalid completion accepted: %+v, err = %v", value, err)
		}
	}
}
