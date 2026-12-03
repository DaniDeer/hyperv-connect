package main

import (
	"io"
	"log"
	"net/netip"
	"time"

	"controlled-connectivity/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	maxInFlight  = 32
	testTimeout  = 10 * time.Second
	maxTestBytes = 64 * 1024
)

func registerTCPHandler(
	s *stack.Stack,
	p policy.Policy,
	enableLocalTest bool,
) {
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

			if !enableLocalTest {
				log.Printf(
					"TCP policy: ALLOW destination=%s (audit only)",
					destination,
				)
				request.Complete(true)
				return
			}

			log.Printf(
				"TCP policy: ALLOW destination=%s (local test)",
				destination,
			)

			var queue waiter.Queue

			endpoint, err := request.CreateEndpoint(&queue)
			if err != nil {
				log.Printf(
					"TCP endpoint creation failed: %v",
					err,
				)
				request.Complete(true)
				return
			}

			request.Complete(false)

			conn := gonet.NewTCPConn(&queue, endpoint)

			go func() {
				defer conn.Close()

				if err := conn.SetDeadline(
					time.Now().Add(testTimeout),
				); err != nil {
					log.Printf("TCP deadline failed: %v", err)
					return
				}

				n, err := io.Copy(
					conn,
					io.LimitReader(conn, maxTestBytes),
				)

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
