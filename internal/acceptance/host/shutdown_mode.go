package host

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var errHostShutdownVerifierUnavailable = errors.New(
	"host shutdown: final verification unavailable",
)

type hostShutdownFinalVerifier func(
	string,
	string,
	hostevidence.ShutdownExpectation,
) (hostevidence.VerifiedHostShutdownEvidence, error)

type hostShutdownAdditionalVerifier func(
	string,
	string,
	hostevidence.ShutdownExpectation,
	func(evidence.Snapshot) error,
) (hostevidence.VerifiedHostShutdownEvidence, error)

// newHostShutdownModeVerifier selects the final evidence contract
// without acquiring evidence or performing shutdown operations.
func newHostShutdownModeVerifier(
	mode profile.Mode,
	baseline hostCapacityBaseline,
) (hostShutdownFinalVerifier, error) {
	return newHostShutdownModeVerifierWith(
		mode,
		baseline,
		hostevidence.VerifyHostShutdownEvidence,
		hostevidence.VerifyHostShutdownEvidenceWithAdditionalCheck,
	)
}

func newHostShutdownModeVerifierWith(
	mode profile.Mode,
	baseline hostCapacityBaseline,
	standard hostShutdownFinalVerifier,
	additional hostShutdownAdditionalVerifier,
) (hostShutdownFinalVerifier, error) {
	switch mode {
	case profile.ModeStandard:
		if standard == nil {
			return nil, errHostShutdownVerifierUnavailable
		}

		if baseline != (hostCapacityBaseline{}) {
			return nil, errInvalidHostCapacityEvidence
		}

		return standard, nil

	case profile.ModeCapacity:
		if additional == nil {
			return nil, errHostShutdownVerifierUnavailable
		}

		if !baseline.valid(baseline.timestamp) {
			return nil, errInvalidHostCapacityEvidence
		}

		return func(
			consolePath string,
			filePath string,
			expected hostevidence.ShutdownExpectation,
		) (hostevidence.VerifiedHostShutdownEvidence, error) {
			if expected.InstanceID != baseline.instanceID ||
				expected.VMID != baseline.vmID ||
				expected.RuntimeID != 2 {
				return hostevidence.VerifiedHostShutdownEvidence{},
					errInvalidHostCapacityEvidence
			}

			verified, err := additional(
				consolePath,
				filePath,
				expected,
				func(snapshot evidence.Snapshot) error {
					return verifyFinalHostCapacity(snapshot, baseline)
				},
			)
			if err != nil {
				return hostevidence.VerifiedHostShutdownEvidence{}, err
			}

			return verified, nil
		}, nil

	default:
		return nil, errHostShutdownVerifierUnavailable
	}
}
