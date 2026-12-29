// Package verify implements offline native acceptance verification.
package verify

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const maxRecoverySeconds = 120

var errInvalidAcceptanceTAP = errors.New(
	"offline acceptance: invalid TAP contract",
)

type acceptanceTAPKind uint8

const (
	tapHostRegression acceptanceTAPKind = iota + 1
	tapHostAcceptance
	tapGuestConnectivity
	tapGuestRecovery
)

func expectedHostTAPChecks() []evidence.TAPCheck {
	return []evidence.TAPCheck{
		{Description: "Hypervisor present"},
		{Description: "Hyper-V Virtual Machine Management running"},
		{Description: "Host binary integrity"},
		{Description: "Test binary integrity"},
		{Description: "Gateway test binary integrity"},
		{Description: "Dependency diagnostic test binary integrity"},
	}
}

func expectedRegressionTAPChecks() []evidence.TAPCheck {
	return append(
		expectedHostTAPChecks(),
		evidence.TAPCheck{Description: "Windows regression suite"},
		evidence.TAPCheck{Description: "Windows gateway regression suite"},
		evidence.TAPCheck{Description: "Windows dependency diagnostic regression suite"},
		evidence.TAPCheck{
			Description: "Structured runtime evidence not requested",
			Skipped:     true,
		},
	)
}

func expectedAcceptanceTAPChecks() []evidence.TAPCheck {
	return append(
		expectedHostTAPChecks(),
		evidence.TAPCheck{
			Description: "Windows regression explicitly skipped",
			Skipped:     true,
		},
		evidence.TAPCheck{
			Description: "Windows gateway regression explicitly skipped",
			Skipped:     true,
		},
		evidence.TAPCheck{
			Description: "Windows dependency regression explicitly skipped",
			Skipped:     true,
		},
		evidence.TAPCheck{Description: "Console and file structured JSON evidence"},
		evidence.TAPCheck{Description: "Console runtime lifecycle and recovery"},
		evidence.TAPCheck{Description: "File runtime lifecycle and recovery"},
		evidence.TAPCheck{Description: "Console TCP UDP policy and metric evidence"},
		evidence.TAPCheck{Description: "File TCP UDP policy and metric evidence"},
		evidence.TAPCheck{Description: "Matching critical logging sink evidence"},
		evidence.TAPCheck{Description: "Successful host process exit"},
	)
}

func expectedGuestTAPChecks() []evidence.TAPCheck {
	return []evidence.TAPCheck{
		{Description: "Guest interface exists"},
		{Description: "Expected guest IPv4 address"},
		{Description: "Default route through gateway"},
		{Description: "Local HTTP service"},
		{Description: "Local DNS over UDP"},
		{Description: "Local DNS over TCP"},
		{Description: "Default system resolver"},
		{Description: "Host DNS over UDP"},
		{Description: "Host DNS over TCP"},
		{Description: "Host DNS through system resolver"},
		{
			Description: "External TCP: no authorized endpoint configured",
			Skipped:     true,
		},
		{
			Description: "Negative TCP policy: no test endpoint configured",
			Skipped:     true,
		},
	}
}

// expectedTAPChecks returns a fresh contract for each verification.
// These contracts independently check the persisted producer evidence.
func expectedTAPChecks(kind acceptanceTAPKind) []evidence.TAPCheck {
	switch kind {
	case tapHostRegression:
		return expectedRegressionTAPChecks()

	case tapHostAcceptance:
		return expectedAcceptanceTAPChecks()

	case tapGuestConnectivity:
		return expectedGuestTAPChecks()

	case tapGuestRecovery:
		return []evidence.TAPCheck{
			{Description: "Initial gateway connectivity"},
			{Description: "Transport interruption"},
			{Description: "Gateway recovery"},
		}

	default:
		return nil
	}
}

func verifyRecoveryTAPDuration(comments []string) (time.Duration, error) {
	if len(comments) != 1 {
		return 0, errInvalidAcceptanceTAP
	}

	value, found := strings.CutPrefix(
		comments[0], "Recovery observation: ",
	)
	if !found {
		return 0, errInvalidAcceptanceTAP
	}

	value, found = strings.CutSuffix(value, " seconds")
	if !found {
		return 0, errInvalidAcceptanceTAP
	}

	seconds, err := strconv.Atoi(value)

	if err != nil ||
		seconds < 0 ||
		seconds >= maxRecoverySeconds ||
		strconv.Itoa(seconds) != value {
		return 0, errInvalidAcceptanceTAP
	}

	return time.Duration(seconds) * time.Second, nil
}

// verifyTAPEvidence validates the exact acceptance report contract.
// Only recovery reports return a measured recovery duration.
func verifyTAPEvidence(
	path string,
	kind acceptanceTAPKind,
) (time.Duration, error) {
	expected := expectedTAPChecks(kind)
	if expected == nil {
		return 0, errInvalidAcceptanceTAP
	}

	report, err := evidence.ReadTAP(path)
	if err != nil {
		return 0, err
	}

	if !slices.Equal(report.Checks, expected) {
		return 0, errInvalidAcceptanceTAP
	}

	if kind == tapGuestRecovery {
		return verifyRecoveryTAPDuration(report.Comments)
	}

	if len(report.Comments) != 0 {
		return 0, errInvalidAcceptanceTAP
	}

	return 0, nil
}
