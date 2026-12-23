package receipt

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
)

// ErrRunIDGeneration indicates that a valid random run identifier
// could not be generated.
var ErrRunIDGeneration = errors.New("acceptance run identifier generation failed")

// ErrReceiptMismatch indicates that valid receipt data does not
// match the expected acceptance run or related evidence.
var ErrReceiptMismatch = errors.New("acceptance receipt mismatch")

// NewRunID generates a cryptographically random acceptance run identifier.
func NewRunID() (string, error) {
	return generateRunID(rand.Reader)
}

func generateRunID(reader io.Reader) (string, error) {
	var entropy [16]byte

	if _, err := io.ReadFull(reader, entropy[:]); err != nil {
		return "", ErrRunIDGeneration
	}

	runID := hex.EncodeToString(entropy[:])

	if !validRunID(runID) {
		return "", ErrRunIDGeneration
	}

	return runID, nil
}

// ValidateRun verifies the receipt structure, kind and run identifier.
func ValidateRun(
	value Receipt,
	expectedKind Kind,
	expectedRunID string,
) error {
	if !validRunID(expectedRunID) {
		return ErrInvalidReceipt
	}

	if _, err := Encode(value); err != nil {
		return ErrInvalidReceipt
	}

	if value.Kind != expectedKind ||
		value.RunID != expectedRunID {
		return ErrReceiptMismatch
	}

	return nil
}

// ValidateCompletion correlates readiness, verified host shutdown,
// and guest completion evidence for the same acceptance run.
func ValidateCompletion(
	ready Receipt,
	stopped Receipt,
	accepted Receipt,
) error {
	for _, value := range []Receipt{ready, stopped, accepted} {
		if _, err := Encode(value); err != nil {
			return ErrInvalidReceipt
		}
	}

	if ready.Kind != ShutdownReady ||
		stopped.Kind != HostStopped ||
		accepted.Kind != GuestAccepted {
		return ErrReceiptMismatch
	}

	if stopped.RunID != ready.RunID ||
		accepted.RunID != ready.RunID {
		return ErrReceiptMismatch
	}

	if accepted.ConsoleSHA256 != stopped.ConsoleSHA256 {
		return ErrReceiptMismatch
	}

	if accepted.Counters.SentDatagrams < ready.Counters.SentDatagrams ||
		accepted.Counters.ReceivedDatagrams < ready.Counters.ReceivedDatagrams ||
		accepted.Counters.SentBytes < ready.Counters.SentBytes ||
		accepted.Counters.ReceivedBytes < ready.Counters.ReceivedBytes {
		return ErrReceiptMismatch
	}

	return nil
}
