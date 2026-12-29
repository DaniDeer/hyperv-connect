package guest

import (
	"context"
	"errors"
	"os"
	"runtime"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
)

var (
	errGuestOperatorTerminal = errors.New(
		"guest operator terminal unavailable",
	)
	errGuestOperatorTerminalPlatform = errors.New(
		"unsupported guest operator terminal platform",
	)
)

type guestOperatorTerminalInspect func(
	*os.File,
) (os.FileInfo, error)

type guestOperatorTerminalBind func(
	*os.File,
) (operator.ByteInput, error)

// validateGuestOperatorTerminal requires an actual readable Linux
// terminal without consuming input or acquiring the caller's file.
func validateGuestOperatorTerminal(
	ctx context.Context,
	input *os.File,
) error {
	return validateGuestOperatorTerminalWith(
		ctx,
		input,
		runtime.GOOS,
		(*os.File).Stat,
		operator.NewNativeInput,
	)
}

func validateGuestOperatorTerminalWith(
	ctx context.Context,
	input *os.File,
	platform string,
	inspect guestOperatorTerminalInspect,
	bind guestOperatorTerminalBind,
) error {
	if ctx == nil || input == nil || inspect == nil || bind == nil {
		return errGuestOperatorTerminal
	}

	if err := ctx.Err(); err != nil {
		return errors.Join(errGuestOperatorTerminal, err)
	}

	if platform != "linux" {
		return errors.Join(
			errGuestOperatorTerminal,
			errGuestOperatorTerminalPlatform,
		)
	}

	info, err := inspect(input)

	if cancelled := ctx.Err(); cancelled != nil {
		return errors.Join(
			errGuestOperatorTerminal,
			err,
			cancelled,
		)
	}

	if err != nil {
		return errors.Join(errGuestOperatorTerminal, err)
	}

	// The general operator input adapter also supports pipes.
	// Interactive guest acceptance requires a character device
	// with an actual readable terminal descriptor.
	if info == nil ||
		info.Mode()&os.ModeType != (os.ModeDevice|os.ModeCharDevice) {
		return errGuestOperatorTerminal
	}

	// Reuse the qualified native descriptor validation.
	// Constructing the adapter does not read or acquire input.
	adapter, err := bind(input)

	if cancelled := ctx.Err(); cancelled != nil {
		return errors.Join(
			errGuestOperatorTerminal,
			err,
			cancelled,
		)
	}

	if err != nil {
		return errors.Join(errGuestOperatorTerminal, err)
	}

	if adapter == nil {
		return errGuestOperatorTerminal
	}

	return nil
}
