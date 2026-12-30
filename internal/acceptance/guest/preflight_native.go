package guest

import (
	"context"
	"errors"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

// guestNativePreflightStreams contains separately borrowed operator
// input, canonical receipt output, and diagnostic output.
type guestNativePreflightStreams struct {
	input       *os.File
	output      *os.File
	diagnostics *os.File
}

// valid rejects missing or directly aliased stream handles.
func (streams guestNativePreflightStreams) valid() bool {
	return streams.input != nil &&
		streams.output != nil &&
		streams.diagnostics != nil &&
		streams.input != streams.output &&
		streams.input != streams.diagnostics &&
		streams.output != streams.diagnostics
}

// guestNativePreflight contains prepared acceptance resources
// and independently validated operator adapters.
//
// On failure, no operator adapters or runnable service are
// transferred. An acquired report directory identity is retained.
type guestNativePreflight struct {
	prepared         guestPreflight
	readByte         operator.ByteInput
	writeReceipt     operator.LineOutput
	writeInstruction operator.InstructionOutput
}

// guestNativePreflightOperations contains the native prerequisite
// bindings without introducing global mutable dependencies.
type guestNativePreflightOperations struct {
	validateTerminal func(context.Context, *os.File) error
	bindInput        func(*os.File) (operator.ByteInput, error)
	bindReceipt      func(*os.File) (operator.LineOutput, error)
	bindInstruction  func(*os.File) (operator.InstructionOutput, error)
	validateReport   func(context.Context, string) error
	validateNetwork  func(context.Context, profile.GuestNetworkProfile) error
	prepareService   func(context.Context, guestServiceCommandStreams) (*guestServiceLifecycle, error)
	createReport     func(context.Context, string) (bool, error)
}

func (operations guestNativePreflightOperations) valid() bool {
	return operations.validateTerminal != nil &&
		operations.bindInput != nil &&
		operations.bindReceipt != nil &&
		operations.bindInstruction != nil &&
		operations.validateReport != nil &&
		operations.validateNetwork != nil &&
		operations.prepareService != nil &&
		operations.createReport != nil
}

// bindGuestNativePreflightOperator validates the terminal before
// constructing adapters. It neither consumes input nor closes
// or writes to any borrowed stream.
func bindGuestNativePreflightOperator(
	ctx context.Context,
	streams guestNativePreflightStreams,
	operations guestNativePreflightOperations,
) (guestNativePreflight, error) {
	err := operations.validateTerminal(ctx, streams.input)

	if status := guestPreflightStatus(ctx, err); status != nil {
		return guestNativePreflight{}, status
	}

	readByte, err := operations.bindInput(streams.input)
	if status := guestPreflightStatus(ctx, err); status != nil {
		return guestNativePreflight{}, status
	}

	if readByte == nil {
		return guestNativePreflight{}, errors.Join(
			errGuestPreflight,
			operator.ErrNativeInputUnavailable,
		)
	}

	writeReceipt, err := operations.bindReceipt(streams.output)
	if status := guestPreflightStatus(ctx, err); status != nil {
		return guestNativePreflight{}, status
	}

	if writeReceipt == nil {
		return guestNativePreflight{}, errors.Join(
			errGuestPreflight,
			operator.ErrNativeOutputUnavailable,
		)
	}

	writeInstruction, err := operations.bindInstruction(
		streams.diagnostics,
	)
	if status := guestPreflightStatus(ctx, err); status != nil {
		return guestNativePreflight{}, status
	}

	if writeInstruction == nil {
		return guestNativePreflight{}, errors.Join(
			errGuestPreflight,
			operator.ErrNativeOutputUnavailable,
		)
	}

	return guestNativePreflight{
		readByte:         readByte,
		writeReceipt:     writeReceipt,
		writeInstruction: writeInstruction,
	}, nil
}

// prepareNativeGuestPreflight binds the qualified guest preflight
// composition to native platform and operator operations.
func prepareNativeGuestPreflight(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
	streams guestNativePreflightStreams,
) (guestNativePreflight, error) {
	return prepareNativeGuestPreflightWith(
		ctx,
		mode,
		settings,
		streams,
		guestNativePreflightOperations{
			validateTerminal: validateGuestOperatorTerminal,
			bindInput:        operator.NewNativeInput,
			bindReceipt:      operator.NewNativeOutput,
			bindInstruction:  operator.NewNativeInstructionOutput,
			validateReport:   validateGuestReportDirectory,
			validateNetwork:  validateGuestDormantNetwork,
			prepareService:   prepareNativeGuestService,
			createReport:     createGuestReportDirectory,
		},
	)
}

// prepareNativeGuestPreflightWith delegates configuration validation,
// prerequisite ordering, service ownership, and report acquisition
// to the qualified preflight composition.
//
// Service command output is isolated from canonical receipt output.
func prepareNativeGuestPreflightWith(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
	streams guestNativePreflightStreams,
	operations guestNativePreflightOperations,
) (guestNativePreflight, error) {
	if ctx == nil || !streams.valid() || !operations.valid() {
		return guestNativePreflight{}, errGuestPreflight
	}

	var adapters guestNativePreflight

	prepared, err := prepareGuestPreflightWith(
		ctx,
		mode,
		settings,
		guestPreflightOperations{
			validateOperator: func(execution context.Context) error {
				var bindErr error

				adapters, bindErr = bindGuestNativePreflightOperator(
					execution,
					streams,
					operations,
				)

				return bindErr
			},
			validateReport:  operations.validateReport,
			validateNetwork: operations.validateNetwork,
			prepareService: func(
				execution context.Context,
			) (*guestServiceLifecycle, error) {
				return operations.prepareService(
					execution,
					guestServiceCommandStreams{
						input:       streams.input,
						output:      streams.diagnostics,
						diagnostics: streams.diagnostics,
					},
				)
			},
			createReport: operations.createReport,
		},
	)

	if err != nil {
		return guestNativePreflight{
			prepared: prepared,
		}, err
	}

	adapters.prepared = prepared

	return adapters, nil
}
