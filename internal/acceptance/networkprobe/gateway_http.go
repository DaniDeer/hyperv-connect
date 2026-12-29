package networkprobe

import (
	"context"
	"errors"
	"net/netip"
)

var errGatewayHTTPUnavailable = errors.New(
	"gateway HTTP service unavailable",
)

// GatewayHTTPSettings identifies the source-bound gateway HTTP
// probe without enabling arbitrary service port selection.
type GatewayHTTPSettings struct {
	Source  netip.Addr
	Gateway netip.Addr
}

// Valid verifies the supported independent IPv4 endpoint identities.
func (settings GatewayHTTPSettings) Valid() bool {
	return validSystemDNSAddress(settings.Source) &&
		validSystemDNSAddress(settings.Gateway) &&
		settings.Source != settings.Gateway
}

// ProbeGatewayHTTP performs one independently validated gateway
// HTTP exchange on the fixed gateway service port.
func ProbeGatewayHTTP(
	ctx context.Context,
	settings GatewayHTTPSettings,
) error {
	return probeGatewayHTTPWith(
		ctx,
		settings,
		probeLocalHTTP,
	)
}

func probeGatewayHTTPWith(
	ctx context.Context,
	settings GatewayHTTPSettings,
	probe func(context.Context, netip.Addr, netip.AddrPort) error,
) error {
	if ctx == nil || !settings.Valid() || probe == nil {
		return errGatewayHTTPUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return errors.Join(errGatewayHTTPUnavailable, err)
	}

	target := netip.AddrPortFrom(
		settings.Gateway,
		localConnectivityHTTPPort,
	)

	err := probe(ctx, settings.Source, target)

	if status := tcpProbeStatus(ctx); err != nil || status != nil {
		return errors.Join(
			errGatewayHTTPUnavailable,
			err,
			status,
		)
	}

	return nil
}
