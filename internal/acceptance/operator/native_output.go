package operator

import (
	"context"
	"errors"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// ErrNativeOutputUnavailable identifies an unsupported or unavailable
// native operator output destination.
var ErrNativeOutputUnavailable = errors.New(
	"acceptance operator: native output unavailable",
)

// nativeLineAttempt writes a prefix of the supplied bytes.
//
// A zero count without an error indicates temporary unavailability.
// Positive counts identify bytes already published and must not be
// retried.
//
// Implementations are nonblocking where supported by the platform.
// Synchronous native console operations are not forcibly interrupted.
type nativeLineAttempt func([]byte) (int, error)

// NewNativeOutput creates an adapter for a supported output destination.
//
// The caller retains ownership of the supplied file and must ensure
// exclusive, sequential access throughout the adapter lifetime.
//
// The adapter does not close the file or abandon blocked background
// operations.
func NewNativeOutput(file *os.File) (LineOutput, error) {
	if file == nil {
		return nil, ErrNativeOutputUnavailable
	}

	attempt, err := newPlatformOutputAttempt(file)
	if err != nil {
		return nil, ErrNativeOutputUnavailable
	}

	return newNativeLineOutput(attempt), nil
}

// newNativeLineOutput publishes one bounded canonical receipt line,
// checking context and process termination around each write attempt.
func newNativeLineOutput(attempt nativeLineAttempt) LineOutput {
	return newNativeBoundedLineOutput(
		attempt,
		validNativeOutputLine,
		ErrInvalidReceiptLine,
	)
}

// newNativeBoundedLineOutput shares native publication mechanics
// while preserving the validation contract of each output channel.
func newNativeBoundedLineOutput(
	attempt nativeLineAttempt,
	validate func(string) bool,
	invalidLine error,
) LineOutput {
	return func(
		ctx context.Context,
		processDone <-chan struct{},
		line string,
	) error {
		if !boundedOperatorContext(ctx) ||
			attempt == nil ||
			validate == nil ||
			invalidLine == nil {
			return ErrInvalidOperation
		}

		if err := operatorStatus(ctx, processDone); err != nil {
			return err
		}

		if !validate(line) {
			return invalidLine
		}

		remaining := []byte(line)

		for len(remaining) != 0 {
			if err := operatorStatus(ctx, processDone); err != nil {
				return err
			}

			count, writeErr := attempt(remaining)

			if err := operatorStatus(ctx, processDone); err != nil {
				return err
			}

			if count < 0 || count > len(remaining) {
				return ErrReceiptOutput
			}

			if writeErr != nil {
				return writeErr
			}

			if count != 0 {
				remaining = remaining[count:]
				continue
			}

			if err := waitNativeInput(ctx, processDone); err != nil {
				return err
			}
		}

		return operatorStatus(ctx, processDone)
	}
}

// validNativeOutputLine requires exactly one canonical LF-terminated
// receipt without normalization or supplementary output.
func validNativeOutputLine(line string) bool {
	if len(line) < 2 ||
		len(line) > receipt.MaxLineBytes+1 ||
		line[len(line)-1] != '\n' {
		return false
	}

	_, err := receipt.Parse(line[:len(line)-1])

	return err == nil
}
