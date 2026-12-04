package main

import (
	"context"
	"log"
	"net/netip"
	"time"

	"controlled-connectivity/internal/echo"
	"controlled-connectivity/internal/externalrelay"
	"controlled-connectivity/internal/lifecycle"
	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/relay"
	"controlled-connectivity/internal/session"
	"controlled-connectivity/internal/transport"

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
	mode forwardingMode,
	t transport.Transport,
) {
	sessionLifetime := testTimeout

	if mode == forwardingExternalTest {
		sessionLifetime = externalSessionLifetime
	}

	sessions, err := session.New(maxActive, sessionLifetime)
	if err != nil {
		log.Fatal("Invalid session configuration: ", err)
	}

	localRelayDestination := netip.MustParseAddrPort(
		"192.168.127.1:9443",
	)

	forwarder := tcp.NewForwarder(
		s,
		0,
		maxInFlight,
		func(request *tcp.ForwarderRequest) {
			parent, releaseHandler, err := runtime.Acquire()
			if err != nil {
				request.Complete(false)
				log.Printf("TCP handler rejected: %v", err)
				return
			}

			defer releaseHandler()

			id := request.ID()

			destination := netip.AddrPortFrom(
				netip.AddrFrom4(id.LocalAddress.As4()),
				id.LocalPort,
			)

			if !p.AllowsTCP(destination) {
				log.Printf(
					"TCP policy: DENY destination=%s",
					destination,
				)

				request.Complete(true)
				return
			}

			switch mode {
			case forwardingAuditOnly:
				log.Printf(
					"TCP policy: ALLOW destination=%s (audit only)",
					destination,
				)

				request.Complete(true)
				return

			case forwardingLocalEcho:
				// Preserve the existing isolated echo mode.

			case forwardingLocalRelay:
				if destination != localRelayDestination {
					log.Printf(
						"TCP local relay: DENY destination=%s",
						destination,
					)

					request.Complete(true)
					return
				}

			case forwardingExternalTest:
				if t == nil {
					log.Printf(
						"TCP external relay: DENY destination=%s "+
							"reason=transport unavailable",
						destination,
					)

					request.Complete(true)
					return
				}

			default:
				log.Printf(
					"TCP handler: DENY destination=%s "+
						"reason=unknown forwarding mode",
					destination,
				)

				request.Complete(true)
				return
			}

			ctx, release, err := sessions.Acquire(parent)
			if err != nil {
				log.Printf(
					"TCP session rejected: destination=%s error=%v",
					destination,
					err,
				)

				request.Complete(true)
				return
			}

			defer release()

			if ctx.Err() != nil {
				request.Complete(false)
				return
			}

			var queue waiter.Queue

			endpoint, endpointErr := request.CreateEndpoint(&queue)
			if endpointErr != nil {
				log.Printf(
					"TCP endpoint creation failed: %v",
					endpointErr,
				)

				request.Complete(ctx.Err() == nil)
				return
			}

			conn := gonet.NewTCPConn(&queue, endpoint)
			defer conn.Close()

			if deadline, exists := ctx.Deadline(); exists {
				if err := conn.SetDeadline(deadline); err != nil {
					log.Printf("TCP deadline failed: %v", err)
					request.Complete(ctx.Err() == nil)
					return
				}
			}

			if ctx.Err() != nil {
				request.Complete(false)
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

			log.Printf(
				"TCP policy: ALLOW destination=%s (%s)",
				destination,
				mode,
			)

			log.Printf(
				"TCP session started: destination=%s mode=%s active=%d/%d",
				destination,
				mode,
				sessions.Active(),
				sessions.Capacity(),
			)

			switch mode {
			case forwardingLocalRelay:
				result, err := serveLocalRelay(ctx, conn)

				log.Printf(
					"TCP local relay ended: destination=%s "+
						"guest_to_target=%d target_to_guest=%d "+
						"error=%v context_error=%v",
					destination,
					result.LeftToRight,
					result.RightToLeft,
					err,
					ctx.Err(),
				)

			case forwardingLocalEcho:
				n, err := echo.Serve(ctx, conn, maxTestBytes)

				log.Printf(
					"TCP local test ended: destination=%s "+
						"bytes=%d error=%v context_error=%v",
					destination,
					n,
					err,
					ctx.Err(),
				)

			case forwardingExternalTest:
				result, err := externalrelay.ServeRelayWithIdleTimeout(
					ctx,
					conn,
					destination,
					p,
					t,
					externalIdleTimeout,
				)

				log.Printf(
					"TCP external relay ended: destination=%s "+
						"guest_to_external=%d external_to_guest=%d "+
						"error=%v context_error=%v",
					destination,
					result.LeftToRight,
					result.RightToLeft,
					err,
					ctx.Err(),
				)
			}
		},
	)

	s.SetTransportProtocolHandler(
		tcp.ProtocolNumber,
		forwarder.HandlePacket,
	)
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
