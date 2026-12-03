package main

import (
	"context"
	"log"
	"net/netip"
	"time"

	"controlled-connectivity/internal/echo"
	"controlled-connectivity/internal/policy"
	"controlled-connectivity/internal/session"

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
)

func registerTCPHandler(
	s *stack.Stack,
	p policy.Policy,
	enableLocalTest bool,
	enableLocalRelay bool,
) {
	sessions, err := session.New(maxActive, testTimeout)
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

			if !enableLocalTest && !enableLocalRelay {
				log.Printf(
					"TCP policy: ALLOW destination=%s (audit only)",
					destination,
				)
				request.Complete(true)
				return
			}

			if enableLocalRelay &&
				destination != localRelayDestination {
				log.Printf(
					"TCP local relay: DENY destination=%s",
					destination,
				)
				request.Complete(true)
				return
			}

			ctx, release, err := sessions.Acquire(
				context.Background(),
			)
			if err != nil {
				log.Printf(
					"TCP session rejected: destination=%s error=%v",
					destination,
					err,
				)
				request.Complete(true)
				return
			}

			var queue waiter.Queue

			endpoint, endpointErr := request.CreateEndpoint(&queue)
			if endpointErr != nil {
				log.Printf(
					"TCP endpoint creation failed: %v",
					endpointErr,
				)
				request.Complete(true)
				release()
				return
			}

			conn := gonet.NewTCPConn(&queue, endpoint)

			deadline, _ := ctx.Deadline()

			if err := conn.SetDeadline(deadline); err != nil {
				log.Printf("TCP deadline failed: %v", err)
				conn.Close()
				request.Complete(true)
				release()
				return
			}

			if ctx.Err() != nil {
				conn.Close()
				request.Complete(true)
				release()
				return
			}

			request.Complete(false)

			mode := "local echo test"
			if enableLocalRelay {
				mode = "local relay test"
			}

			log.Printf(
				"TCP policy: ALLOW destination=%s (%s)",
				destination,
				mode,
			)

			go func() {
				defer release()
				defer conn.Close()

				stop := context.AfterFunc(ctx, func() {
					conn.Close()
				})
				defer stop()

				log.Printf(
					"TCP session started: destination=%s mode=%s active=%d/%d",
					destination,
					mode,
					sessions.Active(),
					sessions.Capacity(),
				)

				if enableLocalRelay {
					result, err := serveLocalRelay(ctx, conn)

					log.Printf(
						"TCP local relay ended: destination=%s "+
							"guest_to_target=%d target_to_guest=%d error=%v",
						destination,
						result.LeftToRight,
						result.RightToLeft,
						err,
					)

					return
				}

				n, err := echo.Serve(ctx, conn, maxTestBytes)

				log.Printf(
					"TCP local test ended: destination=%s bytes=%d error=%v",
					destination,
					n,
					err,
				)
			}()
		},
	)

	s.SetTransportProtocolHandler(
		tcp.ProtocolNumber,
		forwarder.HandlePacket,
	)
}
