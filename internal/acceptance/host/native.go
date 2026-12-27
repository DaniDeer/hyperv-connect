package host

import (
	"context"
	"os"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

const hostGuestAnnouncementTimeout = 30 * time.Second

type hostNativeAdapters struct {
	input        func(*os.File) (operator.ByteInput, error)
	output       func(*os.File) (operator.LineOutput, error)
	instructions func(*os.File) (operator.InstructionOutput, error)
}

// Run executes native host acceptance with borrowed standard streams.
//
// Standard output is reserved for canonical operator receipts.
// Operator instructions and native regression output use diagnostics.
// The caller retains ownership of all supplied files.
func Run(
	ctx context.Context,
	mode profile.Mode,
	settings profile.HostProfile,
	input *os.File,
	output *os.File,
	diagnostics *os.File,
) error {
	if ctx == nil {
		return errHostAcceptanceUnavailable
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if mode != profile.ModeStandard && mode != profile.ModeCapacity {
		return errHostAcceptanceUnavailable
	}

	operations, err := newNativeHostAcceptanceOperations(
		input,
		output,
		diagnostics,
		hostNativeAdapters{
			input:        operator.NewNativeInput,
			output:       operator.NewNativeOutput,
			instructions: operator.NewNativeInstructionOutput,
		},
	)
	if err != nil {
		return err
	}

	return runHostAcceptanceWith(ctx, mode, settings, operations)
}

// newNativeHostAcceptanceOperations binds the qualified native
// components without launching a process or publishing output.
func newNativeHostAcceptanceOperations(
	input *os.File,
	output *os.File,
	diagnostics *os.File,
	adapters hostNativeAdapters,
) (hostAcceptanceOperations, error) {
	if input == nil ||
		output == nil ||
		diagnostics == nil ||
		input == output ||
		input == diagnostics ||
		output == diagnostics ||
		adapters.input == nil ||
		adapters.output == nil ||
		adapters.instructions == nil {
		return hostAcceptanceOperations{}, errHostAcceptanceUnavailable
	}

	readByte, err := adapters.input(input)
	if err != nil {
		return hostAcceptanceOperations{}, err
	}

	if readByte == nil {
		return hostAcceptanceOperations{}, operator.ErrNativeInputUnavailable
	}

	writeReceipt, err := adapters.output(output)
	if err != nil {
		return hostAcceptanceOperations{}, err
	}

	if writeReceipt == nil {
		return hostAcceptanceOperations{}, operator.ErrNativeOutputUnavailable
	}

	writeInstruction, err := adapters.instructions(diagnostics)
	if err != nil {
		return hostAcceptanceOperations{}, err
	}

	if writeInstruction == nil {
		return hostAcceptanceOperations{}, operator.ErrNativeOutputUnavailable
	}

	return hostAcceptanceOperations{
		preflight: func(settings profile.HostProfile) (hostPreflight, error) {
			return prepareHostPreflight(
				settings,
				validateNativeHostEnvironment,
			)
		},
		verifyArtifacts:            artifact.VerifyHostArtifacts,
		newRunID:                   receipt.NewRunID,
		validateReportDestinations: validateHostReportDestinations,
		runRegressions: func(
			ctx context.Context,
			verified artifact.VerifiedHostArtifacts,
		) (hostRegressionResult, error) {
			return runHostRegressions(ctx, verified, diagnostics)
		},
		publishRegressionReport: publishHostRegressionReport,
		startConnector:          startHostConnector,
		runRuntime: func(
			ctx context.Context,
			mode profile.Mode,
			runID string,
			owned *hostProcess,
			destinations evidenceDestinations,
		) error {
			return runOwnedHostRuntime(
				ctx,
				mode,
				runID,
				owned,
				destinations,
				readByte,
				writeReceipt,
				func(
					announcementContext context.Context,
					done <-chan struct{},
				) error {
					return publishHostGuestInstructions(
						announcementContext,
						done,
						mode,
						writeInstruction,
					)
				},
			)
		},
		publishAcceptanceReport: publishHostAcceptanceReport,
	}, nil
}

// publishHostGuestInstructions announces guest execution only after
// the runtime orchestrator has qualified host listener readiness.
//
// All instructions use the separate bounded human-readable channel.
func publishHostGuestInstructions(
	ctx context.Context,
	done <-chan struct{},
	mode profile.Mode,
	output operator.InstructionOutput,
) error {
	if ctx == nil ||
		done == nil ||
		output == nil ||
		(mode != profile.ModeStandard && mode != profile.ModeCapacity) {
		return errHostAcceptanceUnavailable
	}

	bounded, cancel := context.WithTimeout(
		ctx,
		hostGuestAnnouncementTimeout,
	)
	defer cancel()

	lines := []string{
		"Host listener ready. Start native guest acceptance now using the " +
			string(mode) + " profile.\n",
		"Keep this host orchestrator running until acceptance completes.\n",
		"When the host prints SHUTDOWN-AUTHORIZED, copy the complete receipt line to the guest.\n",
		"Paste the complete guest SHUTDOWN-READY receipt into the host when available.\n",
		"Host shutdown is automatic. Do not interrupt the host orchestrator.\n",
		"Copy the complete HOST-STOPPED receipt to the guest.\n",
		"Paste the complete guest GUEST-ACCEPTED receipt into the host.\n",
	}

	for _, line := range lines {
		if err := runHostRuntimeStep(
			bounded,
			done,
			func(stepContext context.Context) error {
				return output(stepContext, done, line)
			},
		); err != nil {
			return err
		}
	}

	return nil
}
