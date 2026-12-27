package networkprobe

import (
	"context"
	"errors"
	"net/netip"
)

var errCapacityProbePhaseUnavailable = errors.New(
	"capacity network probe phase unavailable",
)

type capacityProbePhaseOperations struct {
	external func(
		context.Context,
		netip.Addr,
		[2]netip.AddrPort,
		netip.AddrPort,
		uint8,
	) error

	httpCapacity func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) error

	tcpDNSCapacity func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		string,
		netip.Addr,
	) error

	udpDNS func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		string,
		netip.Addr,
	) error
}

func (ops capacityProbePhaseOperations) valid() bool {
	return ops.external != nil &&
		ops.httpCapacity != nil &&
		ops.tcpDNSCapacity != nil &&
		ops.udpDNS != nil
}

func newNativeCapacityProbePhaseOperations() capacityProbePhaseOperations {
	return capacityProbePhaseOperations{
		external:       runExternalCapacity,
		httpCapacity:   probeLocalHTTPCapacity,
		tcpDNSCapacity: probeLocalTCPDNSCapacity,
		udpDNS:         probeLocalUDPDNS,
	}
}

// RunCapacity executes the external forwarding capacity and
// local gateway service capacity probe sequence.
//
// Successful completion establishes guest-side observations
// only. Host rejection and metric evidence remain necessary
// for complete capacity acceptance.
func RunCapacity(
	ctx context.Context,
	external ExternalProbeSettings,
	local LocalConnectivitySettings,
) error {
	return runCapacityProbePhaseWith(
		ctx,
		external,
		local,
		newNativeCapacityProbePhaseOperations(),
	)
}

func runCapacityProbePhaseWith(
	ctx context.Context,
	external ExternalProbeSettings,
	local LocalConnectivitySettings,
	ops capacityProbePhaseOperations,
) error {
	if ctx == nil ||
		!external.valid() ||
		!local.valid() ||
		external.Source != local.Source ||
		!ops.valid() {
		return errCapacityProbePhaseUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return err
	}

	httpTarget := netip.AddrPortFrom(
		local.Gateway,
		localConnectivityHTTPPort,
	)

	dnsTarget := netip.AddrPortFrom(
		local.Gateway,
		localConnectivityDNSPort,
	)

	steps := []struct {
		name      string
		operation func() error
	}{
		{
			name: "external forwarding capacity",
			operation: func() error {
				return ops.external(
					ctx,
					external.Source,
					external.TCPAllowed,
					external.UDPAllowed,
					external.DNSRCode,
				)
			},
		},
		{
			name: "local HTTP connection capacity",
			operation: func() error {
				return ops.httpCapacity(
					ctx,
					local.Source,
					httpTarget,
				)
			},
		},
		{
			name: "local DNS TCP connection capacity",
			operation: func() error {
				return ops.tcpDNSCapacity(
					ctx,
					local.Source,
					dnsTarget,
					local.DNSName,
					local.DNSAddress,
				)
			},
		},
		{
			name: "local UDP DNS service",
			operation: func() error {
				return ops.udpDNS(
					ctx,
					local.Source,
					dnsTarget,
					local.DNSName,
					local.DNSAddress,
				)
			},
		},
	}

	for _, step := range steps {
		err := runExternalProbePhaseStep(
			ctx,
			step.name,
			step.operation,
		)

		if err != nil {
			return err
		}
	}

	return nil
}
