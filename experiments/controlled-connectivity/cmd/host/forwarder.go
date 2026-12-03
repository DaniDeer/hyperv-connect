package main

import (
	"context"
	"log"
	"net/netip"
	"time"

	"controlled-connectivity/internal/echo"
	"controlled-connectivity/internal/lifecycle"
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
	runtime *lifecycle.Runtime,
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

			deadline, _ := ctx.Deadline()

			if err := conn.SetDeadline(deadline); err != nil {
				log.Printf("TCP deadline failed: %v", err)
				request.Complete(ctx.Err() == nil)
				return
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

			mode := "local echo test"
			if enableLocalRelay {
				mode = "local relay test"
			}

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

			if enableLocalRelay {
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

				return
			}

			n, err := echo.Serve(ctx, conn, maxTestBytes)

			log.Printf(
				"TCP local test ended: destination=%s "+
					"bytes=%d error=%v context_error=%v",
				destination,
				n,
				err,
				ctx.Err(),
			)
		},
	)

	s.SetTransportProtocolHandler(
		tcp.ProtocolNumber,
		forwarder.HandlePacket,
	)
}
