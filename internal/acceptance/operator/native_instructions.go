package operator

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

// ErrInvalidInstructionLine identifies a noncanonical operator
// instruction representation.
var ErrInvalidInstructionLine = errors.New(
	"acceptance operator: invalid instruction line",
)

// InstructionOutput publishes one bounded human-readable instruction
// independently of the canonical receipt output channel.
type InstructionOutput func(
	context.Context,
	<-chan struct{},
	string,
) error

// NewNativeInstructionOutput borrows a supported native output file
// without acquiring ownership of its lifetime.
//
// As with native receipt output, exclusive and sequential access
// remains the responsibility of the caller.
func NewNativeInstructionOutput(
	file *os.File,
) (InstructionOutput, error) {
	if file == nil {
		return nil, ErrNativeOutputUnavailable
	}

	attempt, err := newPlatformOutputAttempt(file)
	if err != nil {
		return nil, ErrNativeOutputUnavailable
	}

	return newNativeInstructionOutput(attempt), nil
}

func newNativeInstructionOutput(
	attempt nativeLineAttempt,
) InstructionOutput {
	return InstructionOutput(newNativeBoundedLineOutput(
		attempt,
		validNativeInstructionLine,
		ErrInvalidInstructionLine,
	))
}

// validNativeInstructionLine permits one nonempty printable ASCII
// instruction terminated by LF.
//
// The receipt protocol prefix is reserved for the receipt channel.
func validNativeInstructionLine(line string) bool {
	if len(line) < 2 || len(line) > receipt.MaxLineBytes+1 {
		return false
	}

	content, terminated := strings.CutSuffix(line, "\n")

	if !terminated ||
		strings.TrimSpace(content) == "" ||
		content == receipt.Version ||
		strings.HasPrefix(content, receipt.Version+" ") {
		return false
	}

	for _, value := range content {
		if value < 0x20 || value > 0x7e {
			return false
		}
	}

	return true
}
