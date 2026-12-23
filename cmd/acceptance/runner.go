package main

import (
	"context"
	"errors"
	"io"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/cli"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

const (
	exitSuccess           = 0
	exitExecutionFailure  = 1
	exitInvocationFailure = 2
)

// profileLoader loads a validated profile for the expected role.
type profileLoader func(
	path string,
	expectedRole profile.Role,
) (profile.Profile, error)

// hostHandler executes host acceptance using validated settings.
type hostHandler func(
	ctx context.Context,
	mode profile.Mode,
	settings profile.HostProfile,
) error

// guestHandler executes guest acceptance using validated settings.
type guestHandler func(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
) error

// verifyHandler verifies evidence using validated settings.
type verifyHandler func(
	ctx context.Context,
	mode profile.Mode,
	settings profile.VerifyProfile,
) error

// commandDependencies contains explicitly supplied command dependencies.
type commandDependencies struct {
	loadProfile profileLoader
	host        hostHandler
	guest       guestHandler
	verify      verifyHandler
}

// run executes an acceptance command without terminating the process.
func run(
	ctx context.Context,
	args []string,
	stdout io.Writer,
	stderr io.Writer,
	deps commandDependencies,
) int {
	invocation, err := cli.Parse(args)
	if err != nil {
		if errors.Is(err, cli.ErrInvalidArguments) {
			return reportCommandFailure(
				stderr,
				"invalid acceptance command line",
				exitInvocationFailure,
			)
		}

		return reportCommandFailure(
			stderr,
			"acceptance argument parsing failed",
			exitExecutionFailure,
		)
	}

	if invocation.HelpRequested {
		help, err := cli.Help(invocation.Command)
		if err != nil {
			return reportCommandFailure(
				stderr,
				"acceptance help unavailable",
				exitExecutionFailure,
			)
		}

		if !writeCommandOutput(stdout, help) {
			return reportCommandFailure(
				stderr,
				"acceptance help output failed",
				exitExecutionFailure,
			)
		}

		return exitSuccess
	}

	if diagnostic := contextFailureDiagnostic(ctx.Err()); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	if deps.loadProfile == nil {
		return reportCommandFailure(
			stderr,
			"acceptance profile loader unavailable",
			exitExecutionFailure,
		)
	}

	// CLI commands and profile roles share canonical role identifiers.
	expectedRole := profile.Role(invocation.Command)

	loaded, err := deps.loadProfile(
		invocation.ProfilePath,
		expectedRole,
	)

	if diagnostic := contextFailureDiagnostic(ctx.Err()); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	if err != nil {
		if diagnostic := contextFailureDiagnostic(err); diagnostic != "" {
			return reportCommandFailure(
				stderr,
				diagnostic,
				exitExecutionFailure,
			)
		}

		if errors.Is(err, profile.ErrInvalidProfile) {
			return reportCommandFailure(
				stderr,
				"invalid acceptance profile",
				exitInvocationFailure,
			)
		}

		return reportCommandFailure(
			stderr,
			"acceptance profile loading failed",
			exitExecutionFailure,
		)
	}

	return dispatchProfile(
		ctx,
		expectedRole,
		loaded,
		stderr,
		deps,
	)
}

// dispatchProfile invokes exactly one handler for a consistent profile.
func dispatchProfile(
	ctx context.Context,
	expectedRole profile.Role,
	loaded profile.Profile,
	stderr io.Writer,
	deps commandDependencies,
) int {
	if diagnostic := contextFailureDiagnostic(ctx.Err()); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	const inconsistentProfile = "acceptance profile loader returned inconsistent profile"
	const unavailableHandler = "acceptance execution unavailable"

	mode := loaded.Mode()

	if loaded.SchemaVersion() != 1 ||
		loaded.Role() != expectedRole ||
		(mode != profile.Mode("standard") &&
			mode != profile.Mode("capacity")) {
		return reportCommandFailure(
			stderr,
			inconsistentProfile,
			exitExecutionFailure,
		)
	}

	var execute func(context.Context) error

	switch expectedRole {
	case profile.Role(cli.CommandHost):
		settings, ok := loaded.Host()
		if !ok {
			return reportCommandFailure(
				stderr,
				inconsistentProfile,
				exitExecutionFailure,
			)
		}

		if deps.host == nil {
			return reportCommandFailure(
				stderr,
				unavailableHandler,
				exitExecutionFailure,
			)
		}

		execute = func(executionContext context.Context) error {
			return deps.host(executionContext, mode, settings)
		}

	case profile.Role(cli.CommandGuest):
		settings, ok := loaded.Guest()
		if !ok {
			return reportCommandFailure(
				stderr,
				inconsistentProfile,
				exitExecutionFailure,
			)
		}

		if deps.guest == nil {
			return reportCommandFailure(
				stderr,
				unavailableHandler,
				exitExecutionFailure,
			)
		}

		execute = func(executionContext context.Context) error {
			return deps.guest(executionContext, mode, settings)
		}

	case profile.Role(cli.CommandVerify):
		settings, ok := loaded.Verify()
		if !ok {
			return reportCommandFailure(
				stderr,
				inconsistentProfile,
				exitExecutionFailure,
			)
		}

		if deps.verify == nil {
			return reportCommandFailure(
				stderr,
				unavailableHandler,
				exitExecutionFailure,
			)
		}

		execute = func(executionContext context.Context) error {
			return deps.verify(executionContext, mode, settings)
		}

	default:
		return reportCommandFailure(
			stderr,
			inconsistentProfile,
			exitExecutionFailure,
		)
	}

	if diagnostic := contextFailureDiagnostic(ctx.Err()); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	err := execute(ctx)

	if diagnostic := contextFailureDiagnostic(ctx.Err()); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	if diagnostic := contextFailureDiagnostic(err); diagnostic != "" {
		return reportCommandFailure(
			stderr,
			diagnostic,
			exitExecutionFailure,
		)
	}

	if err != nil {
		return reportCommandFailure(
			stderr,
			"acceptance execution failed",
			exitExecutionFailure,
		)
	}

	return exitSuccess
}

// contextFailureDiagnostic classifies context failures without exposing errors.
func contextFailureDiagnostic(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "acceptance execution deadline exceeded"

	case errors.Is(err, context.Canceled):
		return "acceptance execution cancelled"

	default:
		return ""
	}
}

// writeCommandOutput requires a complete and successful write.
func writeCommandOutput(writer io.Writer, text string) bool {
	if writer == nil {
		return false
	}

	written, err := io.WriteString(writer, text)

	return err == nil && written == len(text)
}

// reportCommandFailure emits a canonical diagnostic and returns an exit code.
func reportCommandFailure(
	stderr io.Writer,
	diagnostic string,
	exitCode int,
) int {
	if !writeCommandOutput(stderr, diagnostic+"\n") {
		return exitExecutionFailure
	}

	return exitCode
}
