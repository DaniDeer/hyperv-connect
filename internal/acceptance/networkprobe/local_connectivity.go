package networkprobe

import (
	"context"
	"errors"
	"net/netip"
)

const (
	localConnectivityHTTPPort uint16 = 8080
	localConnectivityDNSPort  uint16 = 53
)

var errLocalConnectivityUnavailable = errors.New(
	"local network connectivity unavailable",
)

// LocalConnectivitySettings describes the source-bound
// gateway services and independently expected DNS identities.
type LocalConnectivitySettings struct {
	Source      netip.Addr
	Gateway     netip.Addr
	GatewayName string
	DNSName     string
	DNSAddress  netip.Addr
}

func (settings LocalConnectivitySettings) valid() bool {
	if !validSystemDNSAddress(settings.Source) ||
		!validSystemDNSAddress(settings.Gateway) ||
		!validSystemDNSAddress(settings.DNSAddress) ||
		settings.Source == settings.Gateway ||
		!validProbeEndpoint(
			"tcp4",
			settings.Source,
			netip.AddrPortFrom(
				settings.Gateway,
				localConnectivityHTTPPort,
			),
		) ||
		!validProbeEndpoint(
			"udp4",
			settings.Source,
			netip.AddrPortFrom(
				settings.Gateway,
				localConnectivityDNSPort,
			),
		) {
		return false
	}

	_, gatewayNameValid := canonicalDNSName(
		settings.GatewayName,
	)

	_, dnsNameValid := canonicalDNSName(
		settings.DNSName,
	)

	return gatewayNameValid && dnsNameValid
}

type localConnectivityOperations struct {
	http func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) error

	udpDNS func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		string,
		netip.Addr,
	) error

	tcpDNS func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		string,
		netip.Addr,
	) error

	resolver func(
		context.Context,
		string,
		netip.Addr,
	) error
}

func (ops localConnectivityOperations) valid() bool {
	return ops.http != nil &&
		ops.udpDNS != nil &&
		ops.tcpDNS != nil &&
		ops.resolver != nil
}

func newNativeLocalConnectivityOperations() localConnectivityOperations {
	return localConnectivityOperations{
		http:     probeLocalHTTP,
		udpDNS:   probeLocalUDPDNS,
		tcpDNS:   probeLocalTCPDNS,
		resolver: probeSystemDNS,
	}
}

// RunLocalConnectivity qualifies the gateway HTTP service,
// direct gateway DNS access, and system resolver integration.
func RunLocalConnectivity(
	ctx context.Context,
	settings LocalConnectivitySettings,
) error {
	return runLocalConnectivityWith(
		ctx,
		settings,
		newNativeLocalConnectivityOperations(),
	)
}

// runLocalConnectivityDNS qualifies one DNS identity across
// both direct transports and the configured system resolver.
func runLocalConnectivityDNS(
	ctx context.Context,
	settings LocalConnectivitySettings,
	label string,
	name string,
	address netip.Addr,
	ops localConnectivityOperations,
) error {
	target := netip.AddrPortFrom(
		settings.Gateway,
		localConnectivityDNSPort,
	)

	err := runExternalProbePhaseStep(
		ctx,
		label+" DNS over UDP",
		func() error {
			return ops.udpDNS(
				ctx,
				settings.Source,
				target,
				name,
				address,
			)
		},
	)

	if err != nil {
		return err
	}

	err = runExternalProbePhaseStep(
		ctx,
		label+" DNS over TCP",
		func() error {
			return ops.tcpDNS(
				ctx,
				settings.Source,
				target,
				name,
				address,
			)
		},
	)

	if err != nil {
		return err
	}

	return runExternalProbePhaseStep(
		ctx,
		label+" DNS through system resolver",
		func() error {
			return ops.resolver(
				ctx,
				name,
				address,
			)
		},
	)
}

func runLocalConnectivityWith(
	ctx context.Context,
	settings LocalConnectivitySettings,
	ops localConnectivityOperations,
) error {
	if ctx == nil ||
		!settings.valid() ||
		!ops.valid() {
		return errLocalConnectivityUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return err
	}

	err := runExternalProbePhaseStep(
		ctx,
		"gateway HTTP service",
		func() error {
			return ops.http(
				ctx,
				settings.Source,
				netip.AddrPortFrom(
					settings.Gateway,
					localConnectivityHTTPPort,
				),
			)
		},
	)

	if err != nil {
		return err
	}

	err = runLocalConnectivityDNS(
		ctx,
		settings,
		"gateway",
		settings.GatewayName,
		settings.Gateway,
		ops,
	)

	if err != nil {
		return err
	}

	return runLocalConnectivityDNS(
		ctx,
		settings,
		"host",
		settings.DNSName,
		settings.DNSAddress,
		ops,
	)
}
