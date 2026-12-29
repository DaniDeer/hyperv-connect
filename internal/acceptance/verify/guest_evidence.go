package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errInvalidGuestEvidenceBundle = errors.New(
	"invalid guest acceptance evidence bundle",
)

type guestEvidenceObservation struct {
	initial          receipt.Counters
	recovered        receipt.Counters
	recoveryDuration time.Duration
	completion       receipt.Receipt
}

type guestNetworkReport struct {
	name string
	kind guestNetworkKind
}

func expectedGuestNetworkReports(
	mode profile.Mode,
) []guestNetworkReport {
	reports := []guestNetworkReport{
		{"network-initial.log", guestNetworkInitial},
	}

	if mode == profile.ModeCapacity {
		reports = append(
			reports,
			guestNetworkReport{"network-capacity.log", guestNetworkCapacity},
			guestNetworkReport{"network-hold.log", guestNetworkHold},
		)
	}

	return append(
		reports,
		guestNetworkReport{"network-recovered.log", guestNetworkRecovered},
		guestNetworkReport{"network-shutdown.log", guestNetworkShutdown},
	)
}

func verifyGuestNetworkReports(
	directory string,
	mode profile.Mode,
) (guestEvidenceObservation, error) {
	var result guestEvidenceObservation

	for _, report := range expectedGuestNetworkReports(mode) {
		value, err := verifyGuestNetworkEvidence(
			filepath.Join(directory, report.name),
			report.kind,
		)
		if err != nil {
			return guestEvidenceObservation{}, fmt.Errorf(
				"%w: %s: %w",
				errInvalidGuestEvidenceBundle,
				report.name,
				err,
			)
		}

		switch report.kind {
		case guestNetworkInitial:
			result.initial = value.counters

		case guestNetworkRecovered:
			result.recovered = value.counters

		case guestNetworkShutdown:
			result.completion = value.completion
		}
	}

	return result, nil
}

func verifyGuestTAPReports(directory string) (time.Duration, error) {
	reports := [...]struct {
		name string
		kind acceptanceTAPKind
	}{
		{"guest.tap", tapGuestConnectivity},
		{"recovery.tap", tapGuestRecovery},
		{"guest-recovered.tap", tapGuestConnectivity},
	}

	var recoveryDuration time.Duration

	for _, report := range reports {
		duration, err := verifyTAPEvidence(
			filepath.Join(directory, report.name),
			report.kind,
		)
		if err != nil {
			return 0, fmt.Errorf(
				"%w: %s: %w",
				errInvalidGuestEvidenceBundle,
				report.name,
				err,
			)
		}

		if report.kind == tapGuestRecovery {
			recoveryDuration = duration
		}
	}

	return recoveryDuration, nil
}

// verifyGuestEvidence qualifies every report required by the
// requested acceptance mode before returning any observations.
//
// Capacity-specific evidence supplements the standard requirements.
// The standard mode does not infer a capacity qualification.
func verifyGuestEvidence(
	directory string,
	mode profile.Mode,
) (guestEvidenceObservation, error) {
	if !filepath.IsAbs(directory) ||
		filepath.Clean(directory) != directory ||
		strings.IndexFunc(directory, unicode.IsControl) != -1 {
		return guestEvidenceObservation{}, errInvalidGuestEvidenceBundle
	}

	if mode != profile.ModeStandard &&
		mode != profile.ModeCapacity {
		return guestEvidenceObservation{}, errInvalidGuestEvidenceBundle
	}

	result, err := verifyGuestNetworkReports(directory, mode)
	if err != nil {
		return guestEvidenceObservation{}, err
	}

	duration, err := verifyGuestTAPReports(directory)
	if err != nil {
		return guestEvidenceObservation{}, err
	}

	result.recoveryDuration = duration

	return result, nil
}

// correlateGuestShutdownConsole binds a canonical guest completion
// receipt to the independently observed host console digest.
//
// This comparison does not establish an independent host run identity
// or independently correlate the host and guest flow counters.
func correlateGuestShutdownConsole(
	completion receipt.Receipt,
	digest [sha256.Size]byte,
) error {
	if completion.Kind != receipt.GuestAccepted {
		return receipt.ErrInvalidReceipt
	}

	if _, err := receipt.Encode(completion); err != nil {
		return err
	}

	if completion.ConsoleSHA256 != hex.EncodeToString(digest[:]) {
		return receipt.ErrReceiptMismatch
	}

	return nil
}
