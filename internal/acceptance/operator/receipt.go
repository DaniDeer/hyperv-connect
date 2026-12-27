// Package operator implements bounded acceptance operator communication.
package operator

import (
	"bytes"
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var (
	// ErrInvalidOperation identifies an invalid operator I/O operation.
	ErrInvalidOperation = errors.New("acceptance operator: invalid I/O operation")

	// ErrInvalidReceiptLine identifies an invalid receipt representation.
	ErrInvalidReceiptLine = errors.New("acceptance operator: invalid receipt line")

	// ErrReceiptTooLong identifies an oversized receipt line.
	ErrReceiptTooLong = errors.New("acceptance operator: receipt line exceeds size limit")

	// ErrReceiptInput identifies an unsuccessful receipt input operation.
	ErrReceiptInput = errors.New("acceptance operator: receipt input failed")

	// ErrReceiptOutput identifies an unsuccessful receipt output operation.
	ErrReceiptOutput = errors.New("acceptance operator: receipt output failed")

	// ErrObservedProcessExited identifies premature process termination.
	ErrObservedProcessExited = errors.New("acceptance operator: observed process exited")
)

// ByteInput reads exactly one byte.
//
// Implementations must observe context cancellation, the context deadline,
// and process termination without leaving an abandoned blocking operation.
type ByteInput func(
	ctx context.Context,
	processDone <-chan struct{},
) (byte, error)

// LineOutput publishes exactly one complete receipt line.
//
// Implementations must observe context cancellation, the context deadline,
// and process termination without leaving an abandoned blocking operation.
type LineOutput func(
	ctx context.Context,
	processDone <-chan struct{},
	line string,
) error

// ReadReceipt consumes exactly one bounded, newline-terminated receipt.
//
// LF and CRLF framing are accepted. The receipt payload is validated by
// the canonical receipt codec without trimming or character normalization.
//
// A nil processDone channel permits observation after process termination.
func ReadReceipt(
	ctx context.Context,
	processDone <-chan struct{},
	input ByteInput,
) (receipt.Receipt, error) {
	if !boundedOperatorContext(ctx) || input == nil {
		return receipt.Receipt{}, ErrInvalidOperation
	}

	// Reserve one additional byte for an optional CRLF terminator.
	var storage [receipt.MaxLineBytes + 1]byte

	buffer := storage[:0]

	for {
		if err := operatorStatus(ctx, processDone); err != nil {
			return receipt.Receipt{}, err
		}

		value, inputErr := input(ctx, processDone)

		if err := operatorStatus(ctx, processDone); err != nil {
			return receipt.Receipt{}, err
		}

		if inputErr != nil {
			return receipt.Receipt{}, ErrReceiptInput
		}

		if value == '\n' {
			line := bytes.TrimSuffix(buffer, []byte{'\r'})
			result, err := receipt.Parse(string(line))
			if err != nil {
				return receipt.Receipt{}, ErrInvalidReceiptLine
			}

			if err := operatorStatus(ctx, processDone); err != nil {
				return receipt.Receipt{}, err
			}

			return result, nil
		}

		if len(buffer) >= cap(buffer) ||
			(len(buffer) == receipt.MaxLineBytes && value != '\r') {
			return receipt.Receipt{}, ErrReceiptTooLong
		}

		buffer = append(buffer, value)
	}
}

// WriteReceipt validates and publishes one canonical LF-terminated receipt.
//
// Publication is delegated to the supplied output operation. A successful
// output operation does not override cancellation or process termination.
func WriteReceipt(
	ctx context.Context,
	processDone <-chan struct{},
	output LineOutput,
	value receipt.Receipt,
) error {
	if !boundedOperatorContext(ctx) || output == nil {
		return ErrInvalidOperation
	}

	if err := operatorStatus(ctx, processDone); err != nil {
		return err
	}

	line, err := receipt.Encode(value)
	if err != nil {
		return ErrInvalidReceiptLine
	}

	if err := operatorStatus(ctx, processDone); err != nil {
		return err
	}

	outputErr := output(ctx, processDone, line+"\n")

	if err := operatorStatus(ctx, processDone); err != nil {
		return err
	}

	if outputErr != nil {
		return ErrReceiptOutput
	}

	return nil
}

// boundedOperatorContext requires an explicitly bounded operation.
func boundedOperatorContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	_, bounded := ctx.Deadline()

	return bounded
}

// operatorStatus checks process ownership and context termination.
//
// An observed process exit takes precedence when both termination
// conditions are present.
func operatorStatus(
	ctx context.Context,
	processDone <-chan struct{},
) error {
	select {
	case <-processDone:
		return ErrObservedProcessExited
	default:
	}

	return ctx.Err()
}
