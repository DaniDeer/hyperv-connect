package guest

import (
	"context"
	"errors"
)

var (
	errGuestServiceExecutablesUnavailable = errors.New(
		"guest service executables unavailable",
	)

	errGuestServiceExecutableUntrusted = errors.New(
		"guest service executable is untrusted",
	)
)

// guestServiceExecutableInspect establishes whether a fixed
// system executable candidate is available and trusted.
//
// A false result without error means the candidate is absent.
// A true result without error means inspection succeeded.
//
// Any error invalidates the candidate and prevents fallback,
// regardless of the accompanying availability result.
type guestServiceExecutableInspect func(
	ctx context.Context,
	candidate string,
) (bool, error)

// resolveGuestServiceExecutable inspects candidates in their
// declared priority order.
//
// Only an explicitly absent candidate allows fallback.
func resolveGuestServiceExecutable(
	ctx context.Context,
	candidates []string,
	inspect guestServiceExecutableInspect,
) (string, error) {
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return "", errors.Join(
				errGuestServiceExecutablesUnavailable,
				err,
			)
		}

		available, err := inspect(ctx, candidate)

		status := ctx.Err()

		if err != nil || status != nil {
			return "", errors.Join(
				errGuestServiceExecutablesUnavailable,
				err,
				status,
			)
		}

		if available {
			return candidate, nil
		}
	}

	return "", errGuestServiceExecutablesUnavailable
}

// resolveGuestServiceExecutablesWith resolves only the fixed
// supported native service executable candidates.
//
// Both executables must be established before ownership of
// the resolved command configuration is transferred.
func resolveGuestServiceExecutablesWith(
	ctx context.Context,
	inspect guestServiceExecutableInspect,
) (guestServiceExecutables, error) {
	if ctx == nil || inspect == nil {
		return guestServiceExecutables{},
			errGuestServiceExecutablesUnavailable
	}

	sudo, err := resolveGuestServiceExecutable(
		ctx,
		[]string{
			"/run/wrappers/bin/sudo",
			"/usr/bin/sudo",
			"/bin/sudo",
		},
		inspect,
	)
	if err != nil {
		return guestServiceExecutables{}, err
	}

	systemctl, err := resolveGuestServiceExecutable(
		ctx,
		[]string{
			"/run/current-system/sw/bin/systemctl",
			"/usr/bin/systemctl",
			"/bin/systemctl",
		},
		inspect,
	)
	if err != nil {
		return guestServiceExecutables{}, err
	}

	return guestServiceExecutables{
		sudo:      sudo,
		systemctl: systemctl,
	}, nil
}
