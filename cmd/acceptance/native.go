package main

import (
	"context"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

type nativeHostExecutor func(
	context.Context,
	profile.Mode,
	profile.HostProfile,
	*os.File,
	*os.File,
	*os.File,
) error

type nativeGuestExecutor func(
	context.Context,
	profile.Mode,
	profile.GuestProfile,
	*os.File,
	*os.File,
	*os.File,
) error

func nativeCommandDependencies(
	input *os.File,
	output *os.File,
	diagnostics *os.File,
	execute nativeHostExecutor,
	executeGuest nativeGuestExecutor,
) commandDependencies {
	deps := commandDependencies{
		loadProfile: profile.Load,
	}

	if execute != nil {
		deps.host = func(
			ctx context.Context,
			mode profile.Mode,
			settings profile.HostProfile,
		) error {
			return execute(
				ctx,
				mode,
				settings,
				input,
				output,
				diagnostics,
			)
		}
	}

	if executeGuest != nil {
		deps.guest = func(
			ctx context.Context,
			mode profile.Mode,
			settings profile.GuestProfile,
		) error {
			return executeGuest(
				ctx,
				mode,
				settings,
				input,
				output,
				diagnostics,
			)
		}
	}

	return deps
}
