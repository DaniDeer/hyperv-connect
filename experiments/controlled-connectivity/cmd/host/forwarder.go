package main

import (
	"log"
	"net/netip"

	"controlled-connectivity/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const maxInFlight = 32

func registerTCPAuditHandler(s *stack.Stack, p policy.Policy) {
	forwarder := tcp.NewForwarder(
		s,
		0,
		maxInFlight,
		func(request *tcp.ForwarderRequest) {
			defer request.Complete(true)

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
				return
			}

			log.Printf(
				"TCP policy: ALLOW destination=%s (audit only)",
				destination,
			)
		},
	)

	s.SetTransportProtocolHandler(
		tcp.ProtocolNumber,
		forwarder.HandlePacket,
	)
}
