package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"time"
)

const (
	externalCapacitySnapshotGrace  = 12 * time.Second
	externalCapacityLivenessWindow = 10 * time.Millisecond
)

var errExternalCapacityLivenessFailed = errors.New(
	"network probe: external TCP session no longer usable",
)

type externalCapacityTCPProbe func(
	context.Context,
	netip.Addr,
	netip.AddrPort,
) error

type externalCapacityUDPProbe func(
	context.Context,
	netip.Addr,
	netip.AddrPort,
	uint8,
) error

type externalCapacityOperations struct {
	acquireTCP  localServiceAcquire
	acquireUDP  localServiceAcquire
	exchangeUDP localServiceDNSExchange
	observeTCP  externalCapacityTCPProbe
	observeUDP  externalCapacityUDPProbe
	verifyTCP   localServiceExchange
	wait        udpFlowWait
	readmitTCP  externalCapacityTCPProbe
	readmitUDP  externalCapacityUDPProbe
}

func (operations externalCapacityOperations) valid() bool {
	return operations.acquireTCP != nil &&
		operations.acquireUDP != nil &&
		operations.exchangeUDP != nil &&
		operations.observeTCP != nil &&
		operations.observeUDP != nil &&
		operations.verifyTCP != nil &&
		operations.wait != nil &&
		operations.readmitTCP != nil &&
		operations.readmitUDP != nil
}

// verifyExternalCapacityTCP checks an exclusively owned,
//
// capacity-only TCP connection for observable closure or failure.
// Pending application data is permitted because this connection
// will not subsequently be used for an application exchange.
func verifyExternalCapacityTCP(ctx context.Context, conn net.Conn) error {
	return runProbeIO(ctx, conn, func(socket net.Conn) error {
		deadline := time.Now().Add(externalCapacityLivenessWindow)

		if parentDeadline, ok := ctx.Deadline(); ok &&
			!parentDeadline.After(deadline) {
			return context.DeadlineExceeded
		}

		if err := socket.SetReadDeadline(deadline); err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		var observed [1]byte

		n, readErr := socket.Read(observed[:])

		if err := ctx.Err(); err != nil {
			return err
		}

		if n == 1 && readErr == nil {
			return nil
		}

		if n == 0 &&
			errors.Is(readErr, os.ErrDeadlineExceeded) &&
			!time.Now().Before(deadline) {
			return nil
		}

		return errors.Join(
			errExternalCapacityLivenessFailed,
			readErr,
		)
	})
}

func newNativeExternalCapacityOperations() externalCapacityOperations {
	return externalCapacityOperations{
		acquireTCP:  acquireLocalTCPService,
		acquireUDP:  acquireLocalUDPService,
		exchangeUDP: exchangeLocalUDPDNS,
		observeTCP:  observeAdditionalTCPCapacity,
		observeUDP:  observeAdditionalUDPCapacity,
		verifyTCP:   verifyExternalCapacityTCP,
		wait:        waitProbeDelay,

		readmitTCP: func(
			ctx context.Context,
			source netip.Addr,
			target netip.AddrPort,
		) error {
			return probeTCP(ctx, source, target, false, true)
		},

		readmitUDP: func(
			ctx context.Context,
			source netip.Addr,
			target netip.AddrPort,
			rcode uint8,
		) error {
			_, err := probeUDPFlow(ctx, source, target, rcode, false)

			return err
		},
	}
}

func runExternalCapacity(
	ctx context.Context,
	source netip.Addr,
	tcpTargets [2]netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
) error {
	return runExternalCapacityWith(
		ctx, source, tcpTargets, udpTarget, rcode,
		newNativeExternalCapacityOperations(),
	)
}

func runExternalCapacityStep(
	ctx context.Context,
	step func(context.Context) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return errors.Join(step(ctx), ctx.Err())
}

func runExternalCapacityWith(
	ctx context.Context,
	source netip.Addr,
	tcpTargets [2]netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
	operations externalCapacityOperations,
) error {
	if ctx == nil ||
		!operations.valid() ||
		tcpTargets[0] == tcpTargets[1] ||
		!validProbeEndpoint("tcp4", source, tcpTargets[0]) ||
		!validProbeEndpoint("tcp4", source, tcpTargets[1]) ||
		!validProbeEndpoint("udp4", source, udpTarget) {
		return errInvalidProbeSocket
	}

	if rcode > 15 {
		return errInvalidDNSProbe
	}

	idle := func(ctx context.Context) error {
		return operations.wait(ctx, udpIdleTimeout+udpIdleGrace)
	}

	for _, step := range []func(context.Context) error{
		idle,

		func(ctx context.Context) error {
			return holdExternalCapacity(
				ctx, source, tcpTargets, udpTarget, rcode, operations,
			)
		},

		func(ctx context.Context) error {
			return operations.readmitTCP(ctx, source, tcpTargets[1])
		},

		idle,

		func(ctx context.Context) error {
			return operations.readmitUDP(ctx, source, udpTarget, rcode)
		},

		idle,
	} {
		if err := runExternalCapacityStep(ctx, step); err != nil {
			return err
		}
	}

	return nil
}

// holdExternalCapacity owns the simultaneously admitted sockets.
// Both sockets are released before either readmission operation.
func holdExternalCapacity(
	ctx context.Context,
	source netip.Addr,
	tcpTargets [2]netip.AddrPort,
	udpTarget netip.AddrPort,
	rcode uint8,
	operations externalCapacityOperations,
) (resultErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}

	tcp, err := operations.acquireTCP(ctx, source, tcpTargets[0])

	var udp net.Conn

	defer func() {
		if tcp != nil {
			resultErr = errors.Join(resultErr, tcp.Close())
		}

		if udp != nil {
			resultErr = errors.Join(resultErr, udp.Close())
		}

		resultErr = errors.Join(resultErr, ctx.Err())
	}()

	if err != nil {
		return err
	}

	if tcp == nil {
		return errInvalidProbeSocket
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	udp, err = operations.acquireUDP(ctx, source, udpTarget)

	if sameLocalCapacitySocket(tcp, udp) {
		udp = nil
		return errors.Join(errInvalidProbeSocket, err)
	}

	if err != nil {
		return err
	}

	if udp == nil {
		return errInvalidProbeSocket
	}

	exchange := func(ctx context.Context) error {
		return operations.exchangeUDP(
			ctx, udp, udpFlowDNSName, rcode, netip.Addr{},
		)
	}

	for _, step := range []func(context.Context) error{
		exchange,

		func(ctx context.Context) error {
			return operations.observeTCP(ctx, source, tcpTargets[1])
		},

		func(ctx context.Context) error {
			return operations.observeUDP(ctx, source, udpTarget, rcode)
		},

		exchange,

		func(ctx context.Context) error {
			return operations.verifyTCP(ctx, tcp)
		},

		func(ctx context.Context) error {
			return operations.wait(ctx, externalCapacitySnapshotGrace)
		},
	} {
		if err := runExternalCapacityStep(ctx, step); err != nil {
			return err
		}
	}

	return nil
}
