package guest

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

var (
	errInvalidGuestEvidence = errors.New(
		"invalid guest acceptance evidence",
	)
	errGuestEvidence = errors.New(
		"guest acceptance evidence publication failed",
	)
)

const guestConnectivityEvidenceTAP = `TAP version 13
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

const guestRecoveryEvidenceTAP = `TAP version 13
1..3
ok 1 - Initial gateway connectivity
ok 2 - Transport interruption
ok 3 - Gateway recovery
`

type guestEvidencePhase uint8

const (
	guestEvidenceInitial guestEvidencePhase = iota + 1
	guestEvidenceRecovery
	guestEvidenceRecovered
	guestEvidenceShutdown
)

// guestEvidence describes an already qualified acceptance phase.
// Rendering and publication do not establish phase qualification.
type guestEvidence struct {
	phase      guestEvidencePhase
	mode       profile.Mode
	counters   receipt.Counters
	elapsed    time.Duration
	completion receipt.Receipt
}

type guestEvidenceFile struct {
	name    string
	content string
}

type guestEvidencePublish func(string, []byte) error

func validGuestEvidenceCounters(
	value receipt.Counters,
	count int64,
) bool {
	return value.SentDatagrams == count &&
		value.ReceivedDatagrams == count &&
		value.SentBytes > 0 &&
		value.ReceivedBytes > 0
}

func (evidence guestEvidence) valid() bool {
	if evidence.mode != profile.ModeStandard &&
		evidence.mode != profile.ModeCapacity {
		return false
	}

	switch evidence.phase {
	case guestEvidenceInitial:
		return evidence.elapsed == 0 &&
			evidence.completion == (receipt.Receipt{}) &&
			validGuestEvidenceCounters(evidence.counters, 4)

	case guestEvidenceRecovered:
		return evidence.elapsed == 0 &&
			evidence.completion == (receipt.Receipt{}) &&
			validGuestEvidenceCounters(evidence.counters, 1)

	case guestEvidenceRecovery:
		return evidence.counters == (receipt.Counters{}) &&
			evidence.completion == (receipt.Receipt{}) &&
			evidence.elapsed >= 0 &&
			evidence.elapsed < 120*time.Second

	case guestEvidenceShutdown:
		if evidence.counters != (receipt.Counters{}) ||
			evidence.elapsed != 0 ||
			evidence.completion.Kind != receipt.GuestAccepted {
			return false
		}

		_, err := receipt.Encode(evidence.completion)

		return err == nil

	default:
		return false
	}
}

func renderGuestEvidenceCounters(counters receipt.Counters) string {
	return fmt.Sprintf(
		"Sent datagrams: %d\n"+
			"Received datagrams: %d\n"+
			"Sent bytes: %d\n"+
			"Received bytes: %d\n",
		counters.SentDatagrams,
		counters.ReceivedDatagrams,
		counters.SentBytes,
		counters.ReceivedBytes,
	)
}

func renderGuestInitialEvidence(
	evidence guestEvidence,
) []guestEvidenceFile {
	files := []guestEvidenceFile{
		{
			name: "network-initial.log",
			content: "=== Native network probes: initial ===\n" +
				"[PASS] Local UDP echo\n" +
				"[PASS] Authorized TCP connections\n" +
				"[PASS] TCP policy rejection\n" +
				"[PASS] UDP policy rejection\n" +
				"[PASS] Authorized UDP DNS transfer\n" +
				"[PASS] UDP transfer after idle timeout on same socket\n" +
				renderGuestEvidenceCounters(evidence.counters) +
				"PASS: initial network probes completed.\n",
		},
	}

	if evidence.mode == profile.ModeCapacity {
		files = append(files, guestEvidenceFile{
			name: "network-capacity.log",
			content: "=== Native network probes: capacity ===\n" +
				"[PASS] Guest external TCP and UDP capacity probes\n" +
				"[PASS] Guest local HTTP and DNS capacity probes\n" +
				"[PASS] Capacity attempts complete; host rejection and metric evidence is still required\n" +
				"PASS: capacity network probes completed.\n",
		})
	}

	return append(files, guestEvidenceFile{
		name:    "guest.tap",
		content: guestConnectivityEvidenceTAP,
	})
}

func renderGuestRecoveryEvidence(
	evidence guestEvidence,
) []guestEvidenceFile {
	var files []guestEvidenceFile

	if evidence.mode == profile.ModeCapacity {
		files = append(files, guestEvidenceFile{
			name: "network-hold.log",
			content: "=== Native network probes: recovery hold ===\n" +
				"[PASS] Simultaneous TCP and UDP flows admitted\n" +
				"[PASS] Capacity telemetry interval completed\n" +
				"[PASS] Managed transport interruption verified\n" +
				"[PASS] Recovery hold sockets explicitly released\n",
		})
	}

	return append(files, guestEvidenceFile{
		name: "recovery.tap",
		content: guestRecoveryEvidenceTAP + fmt.Sprintf(
			"# Recovery observation: %d seconds\n",
			evidence.elapsed/time.Second,
		),
	})
}

func renderGuestRecoveredEvidence(
	evidence guestEvidence,
) []guestEvidenceFile {
	return []guestEvidenceFile{
		{
			name: "network-recovered.log",
			content: "=== Native network probes: recovered ===\n" +
				"[PASS] Authorized TCP connections\n" +
				"[PASS] Authorized UDP DNS transfer\n" +
				renderGuestEvidenceCounters(evidence.counters) +
				"PASS: recovered network probes completed.\n",
		},
		{
			name:    "guest-recovered.tap",
			content: guestConnectivityEvidenceTAP,
		},
	}
}

func renderGuestShutdownEvidence(
	evidence guestEvidence,
) []guestEvidenceFile {
	return []guestEvidenceFile{
		{
			name: "network-shutdown.log",
			content: "=== Native network probes: shutdown ===\n" +
				"[PASS] Transport loss independently observed\n" +
				"[PASS] Owned sockets released\n" +
				"[PASS] Managed guest service stopped\n" +
				fmt.Sprintf(
					"Run ID: %s\nHost console SHA256: %s\n",
					evidence.completion.RunID,
					evidence.completion.ConsoleSHA256,
				) +
				renderGuestEvidenceCounters(
					evidence.completion.Counters,
				) +
				"PASS: shutdown network probes completed.\n",
		},
	}
}

func renderGuestEvidence(
	evidence guestEvidence,
) ([]guestEvidenceFile, error) {
	if !evidence.valid() {
		return nil, errInvalidGuestEvidence
	}

	switch evidence.phase {
	case guestEvidenceInitial:
		return renderGuestInitialEvidence(evidence), nil

	case guestEvidenceRecovery:
		return renderGuestRecoveryEvidence(evidence), nil

	case guestEvidenceRecovered:
		return renderGuestRecoveredEvidence(evidence), nil

	case guestEvidenceShutdown:
		return renderGuestShutdownEvidence(evidence), nil

	default:
		return nil, errInvalidGuestEvidence
	}
}

func guestEvidenceStatus(ctx context.Context, cause error) error {
	failure := errors.Join(
		cause,
		guestTransportRecoveryContextError(ctx),
	)

	if failure == nil {
		return nil
	}

	return errors.Join(errGuestEvidence, failure)
}

func publishGuestEvidence(
	ctx context.Context,
	directory string,
	evidence guestEvidence,
) error {
	return publishGuestEvidenceWith(
		ctx,
		directory,
		evidence,
		reportfile.Publish,
	)
}

// publishGuestEvidenceWith publishes each complete file atomically
// without replacement. Phase TAP reports are published after their
// associated network evidence. A failed publication stops the sequence.
//
// Previously published complete evidence remains available for diagnosis.
func publishGuestEvidenceWith(
	ctx context.Context,
	directory string,
	evidence guestEvidence,
	publish guestEvidencePublish,
) error {
	if ctx == nil ||
		!validGuestReportDirectoryPath(directory) ||
		publish == nil {
		return errInvalidGuestEvidence
	}

	files, err := renderGuestEvidence(evidence)
	if err != nil {
		return err
	}

	for _, file := range files {
		if err = guestEvidenceStatus(ctx, nil); err != nil {
			return err
		}

		err = publish(
			filepath.Join(directory, file.name),
			[]byte(file.content),
		)

		if err = guestEvidenceStatus(ctx, err); err != nil {
			return err
		}
	}

	return nil
}
