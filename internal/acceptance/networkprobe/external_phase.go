package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

var errExternalProbePhaseUnavailable = errors.New(
	"external network probe phase unavailable",
)

// ExternalProbeSettings describes the source-bound network
// endpoints used by initial and recovered acceptance probes.
type ExternalProbeSettings struct {
	Source     netip.Addr
	TCPAllowed [2]netip.AddrPort
	TCPDenied  netip.AddrPort
	UDPEcho    netip.AddrPort
	UDPAllowed netip.AddrPort
	UDPDenied  netip.AddrPort
	DNSRCode   uint8
}

func (settings ExternalProbeSettings) valid() bool {
	return validProbeEndpoint(
		"tcp4", settings.Source, settings.TCPAllowed[0],
	) &&
		validProbeEndpoint(
			"tcp4", settings.Source, settings.TCPAllowed[1],
		) &&
		validProbeEndpoint(
			"tcp4", settings.Source, settings.TCPDenied,
		) &&
		validProbeEndpoint(
			"udp4", settings.Source, settings.UDPEcho,
		) &&
		validProbeEndpoint(
			"udp4", settings.Source, settings.UDPAllowed,
		) &&
		validProbeEndpoint(
			"udp4", settings.Source, settings.UDPDenied,
		) &&
		settings.TCPAllowed[0] != settings.TCPAllowed[1] &&
		settings.TCPDenied != settings.TCPAllowed[0] &&
		settings.TCPDenied != settings.TCPAllowed[1] &&
		settings.UDPAllowed != settings.UDPDenied &&
		settings.DNSRCode <= 15
}

type externalProbePhase uint8

const (
	externalProbeInitial externalProbePhase = iota + 1
	externalProbeRecovered
)

type externalProbePhaseOperations struct {
	echo func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) error

	tcp func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		bool,
		bool,
	) error

	denyUDP func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
	) error

	udpFlow func(
		context.Context,
		netip.Addr,
		netip.AddrPort,
		uint8,
		bool,
	) (receipt.Counters, error)
}

func (ops externalProbePhaseOperations) valid() bool {
	return ops.echo != nil &&
		ops.tcp != nil &&
		ops.denyUDP != nil &&
		ops.udpFlow != nil
}

func newNativeExternalProbePhaseOperations() externalProbePhaseOperations {
	return externalProbePhaseOperations{
		echo:    probeUDPEcho,
		tcp:     probeTCP,
		denyUDP: probeUDPDenied,
		udpFlow: probeUDPFlow,
	}
}

// RunInitial executes the initial source-bound network probe
// sequence and returns the successful DNS exchange counters.
func RunInitial(
	ctx context.Context,
	settings ExternalProbeSettings,
	waitForRelease bool,
) (receipt.Counters, error) {
	return runExternalProbePhaseWith(
		ctx,
		settings,
		externalProbeInitial,
		waitForRelease,
		newNativeExternalProbePhaseOperations(),
	)
}

// RunRecovered executes the recovered source-bound network
// probe sequence and returns the successful DNS exchange counters.
func RunRecovered(
	ctx context.Context,
	settings ExternalProbeSettings,
	waitForRelease bool,
) (receipt.Counters, error) {
	return runExternalProbePhaseWith(
		ctx,
		settings,
		externalProbeRecovered,
		waitForRelease,
		newNativeExternalProbePhaseOperations(),
	)
}

func runExternalProbePhaseStep(
	ctx context.Context,
	name string,
	operation func() error,
) error {
	if err := tcpProbeStatus(ctx); err != nil {
		return err
	}

	err := errors.Join(
		operation(),
		tcpProbeStatus(ctx),
	)

	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	return nil
}

func runExternalProbePhaseWith(
	ctx context.Context,
	settings ExternalProbeSettings,
	phase externalProbePhase,
	waitForRelease bool,
	ops externalProbePhaseOperations,
) (receipt.Counters, error) {
	if ctx == nil ||
		!settings.valid() ||
		!ops.valid() ||
		(phase != externalProbeInitial &&
			phase != externalProbeRecovered) {
		return receipt.Counters{},
			errExternalProbePhaseUnavailable
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return receipt.Counters{}, err
	}

	initial := phase == externalProbeInitial

	if initial {
		err := runExternalProbePhaseStep(
			ctx,
			"UDP echo",
			func() error {
				return ops.echo(
					ctx,
					settings.Source,
					settings.UDPEcho,
				)
			},
		)

		if err != nil {
			return receipt.Counters{}, err
		}
	}

	for index, target := range settings.TCPAllowed {
		err := runExternalProbePhaseStep(
			ctx,
			"authorized TCP admission",
			func() error {
				return ops.tcp(
					ctx,
					settings.Source,
					target,
					false,
					waitForRelease && index == 1,
				)
			},
		)

		if err != nil {
			return receipt.Counters{}, err
		}
	}

	if initial {
		err := runExternalProbePhaseStep(
			ctx,
			"TCP policy rejection",
			func() error {
				return ops.tcp(
					ctx,
					settings.Source,
					settings.TCPDenied,
					true,
					false,
				)
			},
		)

		if err != nil {
			return receipt.Counters{}, err
		}

		err = runExternalProbePhaseStep(
			ctx,
			"UDP policy rejection",
			func() error {
				return ops.denyUDP(
					ctx,
					settings.Source,
					settings.UDPDenied,
				)
			},
		)

		if err != nil {
			return receipt.Counters{}, err
		}
	}

	if err := tcpProbeStatus(ctx); err != nil {
		return receipt.Counters{}, err
	}

	counters, err := ops.udpFlow(
		ctx,
		settings.Source,
		settings.UDPAllowed,
		settings.DNSRCode,
		initial,
	)

	if err = errors.Join(err, tcpProbeStatus(ctx)); err != nil {
		return receipt.Counters{},
			fmt.Errorf("UDP flow observation: %w", err)
	}

	expected := int64(1)

	if initial {
		expected = 4
	}

	if !validDNSCounters(counters) ||
		counters.SentDatagrams != expected ||
		counters.ReceivedDatagrams != expected {
		return receipt.Counters{}, errInvalidDNSCounters
	}

	return counters, nil
}
