package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/audit"
	"github.com/DaniDeer/hyperv-connect/internal/echo"
	"github.com/DaniDeer/hyperv-connect/internal/externalrelay"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
	"github.com/DaniDeer/hyperv-connect/internal/session"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	maxInFlight  = 32
	maxActive    = 8
	testTimeout  = 10 * time.Second
	maxTestBytes = 64 * 1024

	externalSessionLifetime = 0 * time.Second
	externalIdleTimeout     = 5 * time.Minute
)

func registerTCPHandler(
	s *stack.Stack,
	runtime *lifecycle.Runtime,
	p policy.Policy,
	mode ForwardingMode,
	t transport.Transport,
	observer *observability.FlowObserver,
	logger *audit.Logger,
) error {
	if observer == nil || logger == nil {
		return fmt.Errorf("TCP observability dependencies are required")
	}

	sessionLifetime := testTimeout

	if mode == ForwardingExternalTest {
		sessionLifetime = externalSessionLifetime
	}

	sessions, err := session.New(maxActive, sessionLifetime)
	if err != nil {
		return fmt.Errorf("invalid TCP session configuration: %w", err)
	}

	localRelayDestination := netip.MustParseAddrPort(
		"192.168.127.1:9443",
	)

	forwarder := tcp.NewForwarder(
		s,
		0,
		maxInFlight,
		func(request *tcp.ForwarderRequest) {
			requestCtx := context.Background()

			observer.Requested(
				requestCtx,
				observability.ProtocolTCP,
			)

			reject := func(reason observability.RejectionReason) {
				observer.Rejected(
					requestCtx,
					observability.ProtocolTCP,
					reason,
				)

				logger.LogAttrs(
					requestCtx,
					slog.LevelInfo,
					"flow.rejected",
					slog.String("reason", reason.String()),
				)
			}

			parent, releaseHandler, err := runtime.Acquire()
			if err != nil {
				request.Complete(false)
				reject(observability.RejectShutdown)
				return
			}

			defer releaseHandler()

			id := request.ID()

			destination := netip.AddrPortFrom(
				netip.AddrFrom4(id.LocalAddress.As4()),
				id.LocalPort,
			)

			if !p.AllowsTCP(destination) {
				request.Complete(true)
				reject(observability.RejectPolicy)
				return
			}

			switch mode {
			case ForwardingAuditOnly:
				request.Complete(true)

				observer.Rejected(
					requestCtx,
					observability.ProtocolTCP,
					observability.RejectMode,
				)

				logger.LogAttrs(
					requestCtx,
					slog.LevelInfo,
					"flow.audit_only",
					slog.String("policy", "allow"),
				)
				return

			case ForwardingLocalEcho:
				// Preserve the existing isolated echo mode.

			case ForwardingLocalRelay:
				if destination != localRelayDestination {
					request.Complete(true)
					reject(observability.RejectPolicy)
					return
				}

			case ForwardingExternalTest:
				if t == nil {
					request.Complete(true)
					reject(observability.RejectMode)
					return
				}

			default:
				request.Complete(true)
				reject(observability.RejectMode)
				return
			}

			ctx, release, err := sessions.Acquire(parent)
			if err != nil {
				request.Complete(true)

				if errors.Is(err, session.ErrCapacity) {
					reject(observability.RejectCapacity)
				} else {
					reject(observability.RejectShutdown)
				}

				return
			}

			defer release()

			if ctx.Err() != nil {
				request.Complete(false)
				reject(observability.RejectShutdown)
				return
			}

			var queue waiter.Queue

			endpoint, endpointErr := request.CreateEndpoint(&queue)
			if endpointErr != nil {
				request.Complete(ctx.Err() == nil)

				if ctx.Err() != nil {
					reject(observability.RejectShutdown)
				} else {
					reject(observability.RejectEndpoint)
				}

				return
			}

			conn := gonet.NewTCPConn(&queue, endpoint)

			var flow *observability.Flow
			var transfer observability.Transfer
			var discardedBytes int64

			outcome := observability.OutcomeCancelled

			defer func() {
				if flow == nil {
					return
				}

				flow.Finish(outcome, transfer)

				attrs := []slog.Attr{
					slog.String("outcome", outcome.String()),
					slog.String("mode", mode.String()),
				}

				attrs = append(
					attrs,
					slog.Int64("sent_bytes", transfer.SentBytes),
					slog.Int64("received_bytes", transfer.ReceivedBytes),
				)

				if mode == ForwardingLocalEcho {
					attrs = append(
						attrs,
						slog.Int64("discarded_bytes", discardedBytes),
					)
				}

				logger.LogAttrs(
					ctx,
					slog.LevelInfo,
					"flow.closed",
					attrs...,
				)
			}()

			// Fallback cleanup also covers failures before relay ownership.
			defer func() {
				_ = conn.Close()
			}()

			if deadline, exists := ctx.Deadline(); exists {
				if err := conn.SetDeadline(deadline); err != nil {
					request.Complete(ctx.Err() == nil)

					if ctx.Err() != nil {
						reject(observability.RejectShutdown)
					} else {
						reject(observability.RejectEndpoint)
					}

					return
				}
			}

			if ctx.Err() != nil {
				request.Complete(false)
				reject(observability.RejectShutdown)
				return
			}

			request.Complete(false)

			cleanupDone := make(chan struct{})

			stop := context.AfterFunc(ctx, func() {
				defer close(cleanupDone)
				_ = conn.Close()
			})

			defer func() {
				if !stop() {
					<-cleanupDone
				}
			}()

			flowCtx, activeFlow := observer.StartFlow(
				ctx,
				observability.ProtocolTCP,
			)

			flow = activeFlow

			switch mode {
			case ForwardingLocalRelay:
				result, err := serveObservedLocalRelay(flowCtx, conn, flow)

				transfer = observability.Transfer{
					SentBytes:     int64(result.LeftToRight),
					ReceivedBytes: int64(result.RightToLeft),
				}

				outcome = externalrelay.ClassifyOutcome(
					flowCtx,
					err,
				)

			case ForwardingLocalEcho:
				result, err := echo.ServeWithStats(
					flowCtx,
					conn,
					maxTestBytes,
				)

				transfer = observability.Transfer{
					SentBytes:     result.ReadBytes,
					ReceivedBytes: result.WrittenBytes,
				}

				discardedBytes = result.DiscardedBytes

				outcome = externalrelay.ClassifyOutcome(
					flowCtx,
					err,
				)

			case ForwardingExternalTest:
				result, err := externalrelay.ServeObservedRelay(
					flowCtx,
					conn,
					destination,
					p,
					t,
					externalIdleTimeout,
					flow,
				)

				transfer = observability.Transfer{
					SentBytes:     int64(result.LeftToRight),
					ReceivedBytes: int64(result.RightToLeft),
				}

				outcome = externalrelay.ClassifyOutcome(
					flowCtx,
					err,
				)
			}
		},
	)

	s.SetTransportProtocolHandler(
		tcp.ProtocolNumber,
		forwarder.HandlePacket,
	)

	return nil
}

// serveExternalRelay wraps the internal externalrelay.ServeRelay function
// to maintain compatibility with existing tests and code.
func serveExternalRelay(
	ctx context.Context,
	guest relay.Connection,
	destination netip.AddrPort,
	p policy.Policy,
	t transport.Transport,
) (relay.Result, error) {
	return externalrelay.ServeRelay(ctx, guest, destination, p, t)
}
