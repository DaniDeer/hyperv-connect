package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/audit"
	"github.com/DaniDeer/hyperv-connect/internal/externalrelay"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
	"github.com/DaniDeer/hyperv-connect/internal/session"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	externalUDPIdleTimeout = 60 * time.Second
)

// registerUDPHandler installs the policy-controlled UDP forwarder.
//
// Admission and guest endpoint creation are synchronous.
// Native socket creation and relay processing run asynchronously
// after successful admission.
func registerUDPHandler(
	s *stack.Stack,
	runtime *lifecycle.Runtime,
	p policy.Policy,
	mode ForwardingMode,
	t transport.Transport,
	observer *observability.FlowObserver,
	logger *audit.Logger,
	resources config.ResourceSettings,
) error {
	return registerUDPHandlerWithIdleTimeout(
		s,
		runtime,
		p,
		mode,
		t,
		observer,
		logger,
		externalUDPIdleTimeout,
		resources,
	)
}

// registerUDPHandlerWithIdleTimeout installs the UDP forwarder
// with an explicit positive idle timeout.
func registerUDPHandlerWithIdleTimeout(
	s *stack.Stack,
	runtime *lifecycle.Runtime,
	p policy.Policy,
	mode ForwardingMode,
	t transport.Transport,
	observer *observability.FlowObserver,
	logger *audit.Logger,
	idleTimeout time.Duration,
	resources config.ResourceSettings,
) error {
	if idleTimeout <= 0 {
		return fmt.Errorf("positive UDP idle timeout required")
	}

	if observer == nil || logger == nil {
		return fmt.Errorf("UDP observability dependencies are required")
	}

	sessions, err := session.New(resources.UDPMaxActiveFlows(), 0)
	if err != nil {
		return fmt.Errorf("create UDP session manager: %w", err)
	}

	forwarder := udp.NewForwarder(
		s,
		func(request *udp.ForwarderRequest) bool {
			requestCtx := context.Background()

			observer.Requested(
				requestCtx,
				observability.ProtocolUDP,
			)

			reject := func(reason observability.RejectionReason) bool {
				observer.Rejected(
					requestCtx,
					observability.ProtocolUDP,
					reason,
				)

				logger.LogAttrs(
					requestCtx,
					slog.LevelInfo,
					"flow.rejected",
					slog.String("reason", reason.String()),
				)

				return false
			}

			parent, releaseHandler, err := runtime.Acquire()
			if err != nil {
				return reject(observability.RejectShutdown)
			}

			// Ownership is transferred to the flow worker only
			// after successful endpoint creation.
			transferred := false

			defer func() {
				if !transferred {
					releaseHandler()
				}
			}()

			id := request.ID()

			if id.LocalAddress.Len() != 4 ||
				id.RemoteAddress.Len() != 4 {
				return reject(observability.RejectInvalidDestination)
			}

			destination := netip.AddrPortFrom(
				netip.AddrFrom4(id.LocalAddress.As4()),
				id.LocalPort,
			)

			if !destination.IsValid() ||
				destination.Addr().IsUnspecified() ||
				destination.Port() == 0 {
				return reject(observability.RejectInvalidDestination)
			}

			if !p.AllowsUDP(destination) {
				return reject(observability.RejectPolicy)
			}

			// External UDP is available only in the explicitly
			// selected external forwarding mode.
			if mode != ForwardingExternalTest || t == nil {
				return reject(observability.RejectMode)
			}

			ctx, releaseSession, err := sessions.Acquire(parent)
			if err != nil {
				if errors.Is(err, session.ErrCapacity) {
					return reject(observability.RejectCapacity)
				}

				return reject(observability.RejectShutdown)
			}

			defer func() {
				if !transferred {
					releaseSession()
				}
			}()

			if ctx.Err() != nil {
				return reject(observability.RejectShutdown)
			}

			var queue waiter.Queue

			endpoint, endpointErr := request.CreateEndpoint(&queue)
			if endpointErr != nil {
				return reject(observability.RejectEndpoint)
			}

			conn := gonet.NewUDPConn(&queue, endpoint)

			guest, err := newGuestUDPEndpoint(ctx, conn)
			if err != nil {
				_ = conn.Close()
				reject(observability.RejectEndpoint)
				return true
			}

			if ctx.Err() != nil {
				_ = guest.Close()
				reject(observability.RejectShutdown)
				return true
			}

			flowCtx, flow := observer.StartFlow(
				ctx,
				observability.ProtocolUDP,
			)

			transferred = true

			go func() {
				defer releaseHandler()
				defer releaseSession()

				outcome := observability.OutcomeCancelled
				var transfer observability.Transfer

				defer func() {
					flow.Finish(outcome, transfer)
				}()

				// serveExternalUDPFlow transfers ownership of the guest endpoint.
				outcome, transfer = serveExternalUDPFlow(
					flowCtx,
					guest,
					destination,
					p,
					t,
					flow,
					logger,
					idleTimeout,
				)
			}()

			return true
		},
	)

	s.SetTransportProtocolHandler(
		udp.ProtocolNumber,
		func(id stack.TransportEndpointID, pkt *stack.PacketBuffer) bool {
			// External UDP forwarding supports unicast traffic only.
			// Leave broadcast and multicast handling to the network stack.
			if isNonUnicastUDP(id, pkt) {
				return false
			}

			// Account for the entire synchronous upstream dispatch.
			// The callback may transfer independent handler ownership
			// to an asynchronous UDP relay worker.
			_, releaseDispatch, err := runtime.Acquire()
			if err != nil {
				// Do not dispatch unmatched UDP traffic after shutdown.
				return true
			}

			defer releaseDispatch()

			return forwarder.HandlePacket(id, pkt)
		},
	)

	return nil
}

// serveExternalUDPFlow connects an admitted guest flow to
// its authorized native destination.
func serveExternalUDPFlow(
	ctx context.Context,
	guest relay.DatagramConnection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
	flow *observability.Flow,
	logger *audit.Logger,
	idleTimeout time.Duration,
) (observability.Outcome, observability.Transfer) {
	result, err := externalrelay.ServeObservedDatagramRelay(
		ctx,
		guest,
		destination,
		p,
		t,
		idleTimeout,
		flow,
	)

	outcome := externalrelay.ClassifyOutcome(ctx, err)

	transfer := observability.Transfer{
		SentBytes:         udpMetricCount(result.LeftToRight.Bytes),
		ReceivedBytes:     udpMetricCount(result.RightToLeft.Bytes),
		SentDatagrams:     udpMetricCount(result.LeftToRight.Datagrams),
		ReceivedDatagrams: udpMetricCount(result.RightToLeft.Datagrams),
	}

	logger.LogAttrs(
		ctx,
		slog.LevelInfo,
		"flow.closed",
		slog.String("outcome", outcome.String()),
		slog.String("mode", ForwardingExternalTest.String()),
		slog.Int64("sent_datagrams", transfer.SentDatagrams),
		slog.Int64("sent_bytes", transfer.SentBytes),
		slog.Int64("received_datagrams", transfer.ReceivedDatagrams),
		slog.Int64("received_bytes", transfer.ReceivedBytes),
	)

	return outcome, transfer
}

// udpMetricCount converts unsigned relay statistics to the
// signed telemetry representation without producing negative values.
//
// Values outside the telemetry range are saturated.
func udpMetricCount(value uint64) int64 {
	if value > math.MaxInt64 {
		return math.MaxInt64
	}

	return int64(value)
}

// isNonUnicastUDP identifies traffic outside the supported
// external UDP unicast forwarding contract.
func isNonUnicastUDP(
	id stack.TransportEndpointID,
	pkt *stack.PacketBuffer,
) bool {
	return pkt.NetworkPacketInfo.LocalAddressBroadcast ||
		header.IsV4MulticastAddress(id.LocalAddress) ||
		header.IsV6MulticastAddress(id.LocalAddress)
}
