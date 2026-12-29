package verify

import (
	"errors"
	"strconv"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errInvalidGuestNetworkEvidence = errors.New(
	"invalid guest network evidence",
)

const maxGuestNetworkEvidenceBytes = 4096

type guestNetworkKind uint8

const (
	guestNetworkInitial guestNetworkKind = iota + 1
	guestNetworkCapacity
	guestNetworkHold
	guestNetworkRecovered
	guestNetworkShutdown
)

type guestNetworkObservation struct {
	counters   receipt.Counters
	completion receipt.Receipt
}

type guestNetworkContract struct {
	prefix    string
	suffix    string
	datagrams int64
}

func expectedGuestNetworkContract(
	kind guestNetworkKind,
) (guestNetworkContract, bool) {
	switch kind {
	case guestNetworkInitial:
		return guestNetworkContract{
			prefix: "=== Native network probes: initial ===\n" +
				"[PASS] Local UDP echo\n" +
				"[PASS] Authorized TCP connections\n" +
				"[PASS] TCP policy rejection\n" +
				"[PASS] UDP policy rejection\n" +
				"[PASS] Authorized UDP DNS transfer\n" +
				"[PASS] UDP transfer after idle timeout on same socket\n",
			suffix:    "PASS: initial network probes completed.\n",
			datagrams: 4,
		}, true

	case guestNetworkCapacity:
		return guestNetworkContract{
			prefix: "=== Native network probes: capacity ===\n" +
				"[PASS] Guest external TCP and UDP capacity probes\n" +
				"[PASS] Guest local HTTP and DNS capacity probes\n" +
				"[PASS] Capacity attempts complete; host rejection and metric evidence is still required\n" +
				"PASS: capacity network probes completed.\n",
		}, true

	case guestNetworkHold:
		return guestNetworkContract{
			prefix: "=== Native network probes: recovery hold ===\n" +
				"[PASS] Simultaneous TCP and UDP flows admitted\n" +
				"[PASS] Capacity telemetry interval completed\n" +
				"[PASS] Managed transport interruption verified\n" +
				"[PASS] Recovery hold sockets explicitly released\n",
		}, true

	case guestNetworkRecovered:
		return guestNetworkContract{
			prefix: "=== Native network probes: recovered ===\n" +
				"[PASS] Authorized TCP connections\n" +
				"[PASS] Authorized UDP DNS transfer\n",
			suffix:    "PASS: recovered network probes completed.\n",
			datagrams: 1,
		}, true

	case guestNetworkShutdown:
		return guestNetworkContract{
			prefix: "=== Native network probes: shutdown ===\n" +
				"[PASS] Transport loss independently observed\n" +
				"[PASS] Owned sockets released\n" +
				"[PASS] Managed guest service stopped\n",
			suffix: "PASS: shutdown network probes completed.\n",
		}, true

	default:
		return guestNetworkContract{}, false
	}
}

func parseGuestNetworkCounter(
	line string,
	prefix string,
) (int64, error) {
	raw, ok := strings.CutPrefix(line, prefix)
	if !ok {
		return 0, errInvalidGuestNetworkEvidence
	}

	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 ||
		strconv.FormatInt(value, 10) != raw {
		return 0, errInvalidGuestNetworkEvidence
	}

	return value, nil
}

func parseGuestNetworkCounters(
	lines []string,
) (receipt.Counters, error) {
	if len(lines) != 5 || lines[4] != "" {
		return receipt.Counters{}, errInvalidGuestNetworkEvidence
	}

	prefixes := [...]string{
		"Sent datagrams: ",
		"Received datagrams: ",
		"Sent bytes: ",
		"Received bytes: ",
	}

	var values [4]int64

	for index, prefix := range prefixes {
		value, err := parseGuestNetworkCounter(lines[index], prefix)
		if err != nil {
			return receipt.Counters{}, err
		}

		values[index] = value
	}

	if values[0] != values[1] {
		return receipt.Counters{}, errInvalidGuestNetworkEvidence
	}

	return receipt.Counters{
		SentDatagrams:     values[0],
		ReceivedDatagrams: values[1],
		SentBytes:         values[2],
		ReceivedBytes:     values[3],
	}, nil
}

func parseGuestNetworkShutdown(
	payload string,
) (guestNetworkObservation, error) {
	lines := strings.Split(payload, "\n")
	if len(lines) != 7 {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	runID, runOK := strings.CutPrefix(lines[0], "Run ID: ")
	digest, digestOK := strings.CutPrefix(
		lines[1], "Host console SHA256: ",
	)

	if !runOK || !digestOK {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	counters, err := parseGuestNetworkCounters(lines[2:])
	if err != nil {
		return guestNetworkObservation{}, err
	}

	completion := receipt.Receipt{
		Kind:          receipt.GuestAccepted,
		RunID:         runID,
		ConsoleSHA256: digest,
		Counters:      counters,
	}

	if _, err := receipt.Encode(completion); err != nil {
		return guestNetworkObservation{}, errors.Join(
			errInvalidGuestNetworkEvidence,
			err,
		)
	}

	return guestNetworkObservation{
		completion: completion,
	}, nil
}

func parseGuestNetworkPayload(
	kind guestNetworkKind,
	contract guestNetworkContract,
	payload string,
) (guestNetworkObservation, error) {
	if kind == guestNetworkShutdown {
		return parseGuestNetworkShutdown(payload)
	}

	if contract.datagrams == 0 {
		if payload != "" {
			return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
		}

		return guestNetworkObservation{}, nil
	}

	counters, err := parseGuestNetworkCounters(
		strings.Split(payload, "\n"),
	)
	if err != nil {
		return guestNetworkObservation{}, err
	}

	if counters.SentDatagrams != contract.datagrams {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	return guestNetworkObservation{
		counters: counters,
	}, nil
}

// verifyGuestNetworkEvidence validates one complete native network
// report. Shutdown correlation and host capacity verification remain
// responsibilities of the enclosing offline acceptance verifier.
func verifyGuestNetworkEvidence(
	path string,
	kind guestNetworkKind,
) (guestNetworkObservation, error) {
	contract, ok := expectedGuestNetworkContract(kind)
	if !ok {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	content, err := evidence.ReadFinalText(
		path,
		maxGuestNetworkEvidenceBytes,
	)
	if err != nil {
		return guestNetworkObservation{}, err
	}

	content = strings.ReplaceAll(content, "\r\n", "\n")

	payload, ok := strings.CutPrefix(content, contract.prefix)
	if !ok {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	payload, ok = strings.CutSuffix(payload, contract.suffix)
	if !ok {
		return guestNetworkObservation{}, errInvalidGuestNetworkEvidence
	}

	return parseGuestNetworkPayload(kind, contract, payload)
}
