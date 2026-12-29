package guest

import (
	"context"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

var (
	errGuestPreflight = errors.New(
		"guest acceptance preflight failed",
	)
	errGuestPreflightSettings = errors.New(
		"invalid guest acceptance preflight settings",
	)
	errGuestPreflightOwnership = errors.New(
		"invalid guest preflight resource ownership",
	)
)

// guestPreflight contains the qualified configuration and prepared
// resources required by subsequent guest acceptance phases.
//
// A successful result owns an exclusively prepared, unstarted
// service handle and a newly created report directory.
//
// On failure, only the identity of an already created report
// directory may be returned. No runnable service is transferred.
type guestPreflight struct {
	mode            profile.Mode
	network         profile.GuestNetworkProfile
	external        networkprobe.ExternalProbeSettings
	local           networkprobe.LocalConnectivitySettings
	service         *guestServiceLifecycle
	reportDirectory string
}

// guestPreflightOperations composes the previously qualified
// components without launching the managed service.
type guestPreflightOperations struct {
	validateOperator func(context.Context) error

	validateReport func(
		context.Context,
		string,
	) error

	validateNetwork func(
		context.Context,
		profile.GuestNetworkProfile,
	) error

	prepareService func(
		context.Context,
	) (*guestServiceLifecycle, error)

	createReport func(
		context.Context,
		string,
	) (bool, error)
}

func (ops guestPreflightOperations) valid() bool {
	return ops.validateOperator != nil &&
		ops.validateReport != nil &&
		ops.validateNetwork != nil &&
		ops.prepareService != nil &&
		ops.createReport != nil
}

// guestPreflightStatus preserves operation failures and cancellation
// under the common guest preflight classification.
func guestPreflightStatus(
	ctx context.Context,
	operationErr error,
) error {
	status := ctx.Err()

	if operationErr == nil && status == nil {
		return nil
	}

	return errors.Join(
		errGuestPreflight,
		operationErr,
		status,
	)
}

// prepareGuestPreflightConfiguration maps typed profile settings
// without acquiring native resources.
//
// Probe validation remains the responsibility of networkprobe.
func prepareGuestPreflightConfiguration(
	mode profile.Mode,
	settings profile.GuestProfile,
) (guestPreflight, error) {
	if (mode != profile.ModeStandard && mode != profile.ModeCapacity) ||
		!validGuestReportDirectoryPath(settings.ReportDirectory) ||
		settings.Network.Interface == "" ||
		!settings.Network.Address.IsValid() ||
		!settings.Network.Address.Contains(settings.Network.Gateway.Address) {
		return guestPreflight{}, errors.Join(
			errGuestPreflight,
			errGuestPreflightSettings,
		)
	}

	external := networkprobe.ExternalProbeSettings{
		Source:     settings.Network.Address.Addr(),
		TCPAllowed: settings.Probes.TCP.Allowed,
		TCPDenied:  settings.Probes.TCP.Denied,
		UDPEcho:    settings.Probes.UDP.Echo,
		UDPAllowed: settings.Probes.UDP.Allowed,
		UDPDenied:  settings.Probes.UDP.Denied,
		DNSRCode:   settings.Probes.DNS.ExpectedRCode,
	}

	local := networkprobe.LocalConnectivitySettings{
		Source:      settings.Network.Address.Addr(),
		Gateway:     settings.Network.Gateway.Address,
		GatewayName: settings.Network.Gateway.Name,
		DNSName:     settings.Probes.DNS.FQDN,
		DNSAddress:  settings.Probes.DNS.ExpectedIPv4,
	}

	if !external.Valid() || !local.Valid() {
		return guestPreflight{}, errors.Join(
			errGuestPreflight,
			errGuestPreflightSettings,
		)
	}

	return guestPreflight{
		mode:     mode,
		network:  settings.Network,
		external: external,
		local:    local,
	}, nil
}

// validateGuestPreflightPrerequisites performs non-acquiring
// observations before interactive service preparation.
func validateGuestPreflightPrerequisites(
	ctx context.Context,
	settings profile.GuestProfile,
	ops guestPreflightOperations,
) error {
	if err := guestPreflightStatus(
		ctx,
		ops.validateOperator(ctx),
	); err != nil {
		return err
	}

	if err := guestPreflightStatus(
		ctx,
		ops.validateReport(ctx, settings.ReportDirectory),
	); err != nil {
		return err
	}

	return guestPreflightStatus(
		ctx,
		ops.validateNetwork(ctx, settings.Network),
	)
}

// acquireGuestPreflightService accepts only a valid prepared handle
// without runtime ownership.
//
// An unexpectedly owned or invalid handle must not be stopped
// or otherwise adopted by preflight.
func acquireGuestPreflightService(
	ctx context.Context,
	prepare func(context.Context) (*guestServiceLifecycle, error),
) (*guestServiceLifecycle, error) {
	service, err := prepare(ctx)
	status := guestPreflightStatus(ctx, err)

	if service == nil && status != nil {
		return nil, status
	}

	if !service.valid() || service.owned {
		return nil, errors.Join(
			errGuestPreflight,
			errGuestPreflightOwnership,
			status,
		)
	}

	if status != nil {
		return nil, errors.Join(
			status,
			service.Close(ctx),
		)
	}

	return service, nil
}

// prepareGuestPreflightWith validates all prerequisites and
// transfers ownership only after successful preparation.
//
// The caller supplies typed profile settings. Their probe and
// resource boundaries must be validated before side effects.
func prepareGuestPreflightWith(
	ctx context.Context,
	mode profile.Mode,
	settings profile.GuestProfile,
	ops guestPreflightOperations,
) (guestPreflight, error) {
	if ctx == nil || !ops.valid() {
		return guestPreflight{}, errGuestPreflight
	}

	if err := guestPreflightStatus(ctx, nil); err != nil {
		return guestPreflight{}, err
	}

	prepared, err := prepareGuestPreflightConfiguration(mode, settings)
	if err != nil {
		return guestPreflight{}, err
	}

	if err := validateGuestPreflightPrerequisites(
		ctx,
		settings,
		ops,
	); err != nil {
		return guestPreflight{}, err
	}

	service, err := acquireGuestPreflightService(ctx, ops.prepareService)
	if err != nil {
		return guestPreflight{}, err
	}

	if err := guestPreflightStatus(ctx, nil); err != nil {
		return guestPreflight{}, errors.Join(err, service.Close(ctx))
	}

	created, err := ops.createReport(ctx, settings.ReportDirectory)

	if !created && err == nil {
		err = errGuestPreflightOwnership
	}

	if status := guestPreflightStatus(ctx, err); status != nil {
		// Retain the identity of an acquired evidence directory,
		// but do not transfer a runnable service after failure.
		failed := guestPreflight{}

		if created {
			failed.reportDirectory = settings.ReportDirectory
		}

		return failed, errors.Join(status, service.Close(ctx))
	}

	prepared.service = service
	prepared.reportDirectory = settings.ReportDirectory

	return prepared, nil
}
