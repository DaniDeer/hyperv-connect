package guest

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const (
	guestHandlerInstructionTimeout = 10 * time.Second

	guestHandlerAuthorizationInstruction = "Paste the host HVC1 SHUTDOWN-AUTHORIZED receipt and press Enter.\n"

	guestHandlerStoppedInstruction = "Copy SHUTDOWN-READY to the host. Paste the host HVC1 HOST-STOPPED receipt and press Enter. Then copy GUEST-ACCEPTED to the host.\n"
)

type guestHandlerShutdownCoordinator func(
	context.Context,
	networkprobe.ExternalProbeSettings,
	guestShutdownOperations,
) (guestShutdownResult, error)

// writeGuestHandlerInstruction bounds diagnostic publication
// without extending the owning receipt operation's deadline.
func writeGuestHandlerInstruction(
	ctx context.Context,
	instruct operator.InstructionOutput,
	line string,
) error {
	if err := guestHandlerStatus(
		ctx,
		"operator instruction",
		nil,
	); err != nil {
		return err
	}

	execution, cancel := context.WithTimeout(
		ctx,
		guestHandlerInstructionTimeout,
	)
	defer cancel()

	err := instruct(execution, nil, line)

	return guestHandlerStatus(
		execution,
		"operator instruction",
		err,
	)
}

// bindGuestHandlerShutdownRead adds the two operator instructions
// to the corresponding qualified sequential receipt reads.
func bindGuestHandlerShutdownRead(
	read func(context.Context) (receipt.Receipt, error),
	instruct operator.InstructionOutput,
) func(context.Context) (receipt.Receipt, error) {
	index := 0

	return func(
		ctx context.Context,
	) (receipt.Receipt, error) {
		instructions := [...]string{
			guestHandlerAuthorizationInstruction,
			guestHandlerStoppedInstruction,
		}

		if index >= len(instructions) {
			return receipt.Receipt{}, errors.Join(
				errGuestHandler,
				errors.New("unexpected shutdown receipt read"),
			)
		}

		if err := writeGuestHandlerInstruction(
			ctx,
			instruct,
			instructions[index],
		); err != nil {
			return receipt.Receipt{}, err
		}

		index++

		value, err := read(ctx)

		if status := guestHandlerStatus(
			ctx,
			"shutdown receipt input",
			err,
		); status != nil {
			return receipt.Receipt{}, status
		}

		return value, nil
	}
}

// bindGuestHandlerShutdownStop refreshes service authorization
// only after the qualified coordinator finishes receipt input and
// releases its held transport resources.
func bindGuestHandlerShutdownStop(
	stop func(context.Context) error,
	authorize func(context.Context) error,
) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := guestHandlerStatus(
			ctx,
			"service authorization",
			nil,
		); err != nil {
			return err
		}

		if err := guestHandlerStatus(
			ctx,
			"service authorization",
			authorize(ctx),
		); err != nil {
			return err
		}

		return guestHandlerStatus(
			ctx,
			"managed service stop",
			stop(ctx),
		)
	}
}

// bindGuestHandlerShutdownWrite preserves the canonical receipt
// channel and prepares final evidence before publishing acceptance.
func bindGuestHandlerShutdownWrite(
	write func(context.Context, receipt.Receipt) error,
	complete guestHandlerCompletion,
) func(context.Context, receipt.Receipt) error {
	return func(
		ctx context.Context,
		value receipt.Receipt,
	) error {
		if err := guestHandlerStatus(
			ctx,
			"shutdown receipt output",
			nil,
		); err != nil {
			return err
		}

		if _, err := receipt.Encode(value); err != nil {
			return guestHandlerStatus(
				ctx,
				"shutdown receipt output",
				err,
			)
		}

		switch value.Kind {
		case receipt.ShutdownReady:

		case receipt.GuestAccepted:
			if err := guestHandlerStatus(
				ctx,
				"local completion evidence",
				complete(ctx, value),
			); err != nil {
				return err
			}

		default:
			return guestHandlerStatus(
				ctx,
				"shutdown receipt output",
				receipt.ErrInvalidReceipt,
			)
		}

		return guestHandlerStatus(
			ctx,
			"shutdown receipt output",
			write(ctx, value),
		)
	}
}

// runGuestHandlerShutdownWith decorates qualified shutdown operations
// with operator instructions, service authorization, and successful
// local evidence preparation before completion receipt publication.
func runGuestHandlerShutdownWith(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
	operations guestShutdownOperations,
	instruct operator.InstructionOutput,
	authorize func(context.Context) error,
	complete guestHandlerCompletion,
	coordinate guestHandlerShutdownCoordinator,
) (guestShutdownResult, error) {
	if ctx == nil ||
		!operations.valid() ||
		instruct == nil ||
		authorize == nil ||
		complete == nil ||
		coordinate == nil {
		return guestShutdownResult{}, errInvalidGuestHandler
	}

	if err := guestHandlerStatus(
		ctx,
		"native shutdown coordination",
		nil,
	); err != nil {
		return guestShutdownResult{}, err
	}

	operations.read = bindGuestHandlerShutdownRead(
		operations.read,
		instruct,
	)

	operations.stop = bindGuestHandlerShutdownStop(
		operations.stop,
		authorize,
	)

	operations.write = bindGuestHandlerShutdownWrite(
		operations.write,
		complete,
	)

	result, err := coordinate(
		ctx,
		settings,
		operations,
	)

	return result, guestHandlerStatus(
		ctx,
		"native shutdown coordination",
		err,
	)
}

func runNativeGuestHandlerShutdown(
	ctx context.Context,
	prepared guestNativePreflight,
	complete guestHandlerCompletion,
) (guestShutdownResult, error) {
	if ctx == nil ||
		!validGuestNativeTransportRecoveryPreflight(
			prepared.prepared,
		) ||
		prepared.readByte == nil ||
		prepared.writeReceipt == nil ||
		prepared.writeInstruction == nil ||
		complete == nil {
		return guestShutdownResult{}, errInvalidGuestHandler
	}

	service := prepared.prepared.service

	return runGuestHandlerShutdownWith(
		ctx,
		prepared.prepared.external,
		bindNativeGuestShutdownOperations(
			prepared.readByte,
			prepared.writeReceipt,
			service.Stop,
		),
		prepared.writeInstruction,
		service.Authorize,
		complete,
		runGuestShutdownWith,
	)
}

// These adapters preserve the context-first handler operation contract
// while forwarding directly to the qualified resource methods.
func closeNativeGuestHandlerRecovery(
	ctx context.Context,
	hold *guestRecoveryHold,
) error {
	return hold.Close(ctx)
}

func closeNativeGuestHandlerShutdown(
	ctx context.Context,
	hold *guestShutdownHold,
) error {
	return hold.Close(ctx)
}

func closeNativeGuestHandlerService(
	ctx context.Context,
	service *guestServiceLifecycle,
) error {
	return service.Close(ctx)
}

func nativeGuestHandlerOperations() guestHandlerOperations {
	return guestHandlerOperations{
		prepare:          prepareNativeGuestPreflight,
		initial:          runNativeGuestInitialPhase,
		openRecovery:     openNativeGuestRecoveryHold,
		observeCapacity:  observeGuestCapacityTelemetry,
		recoverTransport: runNativeGuestTransportRecovery,
		recovered:        runNativeGuestRecoveredPhase,
		publish:          publishGuestEvidence,
		shutdown:         runNativeGuestHandlerShutdown,
		closeRecovery:    closeNativeGuestHandlerRecovery,
		closeShutdown:    closeNativeGuestHandlerShutdown,
		closeService:     closeNativeGuestHandlerService,
	}
}

// Run executes native guest acceptance using the explicitly supplied
// profile and independently owned operator streams.
func Run(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
	input *os.File,
	output *os.File,
	diagnostics *os.File,
) error {
	return runGuestHandlerWith(
		ctx,
		mode,
		settings,
		guestNativePreflightStreams{
			input:       input,
			output:      output,
			diagnostics: diagnostics,
		},
		nativeGuestHandlerOperations(),
	)
}
