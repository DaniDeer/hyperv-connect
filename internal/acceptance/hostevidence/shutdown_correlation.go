package hostevidence

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const (
	shutdownDatagramTolerance = 1
	shutdownByteTolerance     = 4096
)

var errInvalidGuestCounterCorrelation = errors.New(
	"host evidence: invalid guest shutdown counter correlation",
)

// CorrelateGuestCounters compares the independently qualified host
// shutdown probe counters with the accepted guest completion counters.
//
// The owning shutdown coordinator must independently validate the
// guest completion receipt kind, run identity, and console digest.
func (v VerifiedHostShutdownEvidence) CorrelateGuestCounters(
	guest receipt.Counters,
) error {
	if v.hostEvidence.RuntimeCount() != 2 ||
		!isHostEvidenceReference(v.hostEvidence.InstanceID()) ||
		!isHostEvidenceReference(v.hostEvidence.VMID()) {
		return errInvalidGuestCounterCorrelation
	}

	host := v.probe

	if host.ReceivedDatagrams > host.SentDatagrams ||
		guest.ReceivedDatagrams != guest.SentDatagrams {
		return errInvalidGuestCounterCorrelation
	}

	if !withinShutdownCounterTolerance(
		host.SentDatagrams,
		guest.SentDatagrams,
		shutdownDatagramTolerance,
	) || !withinShutdownCounterTolerance(
		host.ReceivedDatagrams,
		guest.ReceivedDatagrams,
		shutdownDatagramTolerance,
	) || !withinShutdownCounterTolerance(
		host.SentBytes,
		guest.SentBytes,
		shutdownByteTolerance,
	) || !withinShutdownCounterTolerance(
		host.ReceivedBytes,
		guest.ReceivedBytes,
		shutdownByteTolerance,
	) {
		return errInvalidGuestCounterCorrelation
	}

	return nil
}

// withinShutdownCounterTolerance validates both counter domains
// before comparing their unsigned difference.
//
// Subtracting the smaller value from the larger value avoids
// overflow introduced by signed subtraction, absolute values,
// or adding the tolerance to a counter near its upper boundary.
func withinShutdownCounterTolerance(
	host uint64,
	guest int64,
	tolerance uint64,
) bool {
	if host == 0 || host > maxShutdownProbeCounter {
		return false
	}

	if guest <= 0 {
		return false
	}

	guestValue := uint64(guest)

	if host >= guestValue {
		return host-guestValue <= tolerance
	}

	return guestValue-host <= tolerance
}
