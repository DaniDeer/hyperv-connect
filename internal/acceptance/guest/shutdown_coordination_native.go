package guest

import (
	"context"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func bindNativeGuestShutdownHeldFlow(
	flow *networkprobe.HeldFlow,
) *guestShutdownHeldFlow {
	if flow == nil {
		return nil
	}

	return &guestShutdownHeldFlow{
		counters: flow.Counters,
		observe:  flow.ObserveShutdown,
		close:    flow.Close,
	}
}

func openNativeGuestShutdownHold(
	ctx context.Context,
	settings networkprobe.ExternalProbeSettings,
) (*guestShutdownHold, error) {
	return openGuestShutdownHoldWith(
		ctx,
		settings,
		func(
			execution context.Context,
			config networkprobe.ExternalProbeSettings,
		) (*guestShutdownHeldFlow, error) {
			flow, err := networkprobe.OpenHeldFlow(execution, config)

			return bindNativeGuestShutdownHeldFlow(flow), err
		},
	)
}

func bindNativeGuestShutdownOperations(
	input operator.ByteInput,
	output operator.LineOutput,
	stop func(context.Context) error,
) guestShutdownOperations {
	return guestShutdownOperations{
		read: func(ctx context.Context) (receipt.Receipt, error) {
			return operator.ReadReceipt(ctx, nil, input)
		},
		write: func(ctx context.Context, value receipt.Receipt) error {
			return operator.WriteReceipt(ctx, nil, output, value)
		},
		open: openNativeGuestShutdownHold,
		stop: stop,
	}
}

func runNativeGuestShutdown(
	ctx context.Context,
	prepared *guestPreflight,
	input operator.ByteInput,
	output operator.LineOutput,
) (guestShutdownResult, error) {
	if ctx == nil ||
		prepared == nil ||
		!validGuestNativeTransportRecoveryPreflight(*prepared) ||
		input == nil || output == nil {
		return guestShutdownResult{}, errInvalidGuestShutdownCoordination
	}

	return runGuestShutdownWith(
		ctx,
		prepared.external,
		bindNativeGuestShutdownOperations(
			input,
			output,
			prepared.service.Stop,
		),
	)
}
