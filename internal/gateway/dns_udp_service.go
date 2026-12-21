package gateway

import (
	"context"
	"encoding/binary"
	"log/slog"
	"net"
	"sync"

	"github.com/DaniDeer/hyperv-connect/internal/dnsproxy"

	"github.com/miekg/dns"
)

const dnsWireHeaderSize = 12

// dnsUDPService bounds request processing before creating workers.
//
// The receive loop owns admission. Each admitted worker owns
// exactly one slot until parsing, resolution and delivery finish.
type dnsUDPService struct {
	conn    net.PacketConn
	resolve func(*dns.Msg) *dns.Msg
	logger  *slog.Logger
	slots   chan struct{}
}

func newDNSUDPService(
	conn net.PacketConn,
	resolve func(*dns.Msg) *dns.Msg,
	logger *slog.Logger,
	limit int,
) *dnsUDPService {
	return &dnsUDPService{
		conn:    conn,
		resolve: resolve,
		logger:  logger,
		slots:   make(chan struct{}, limit),
	}
}

// serve owns the UDP receive loop and all request workers.
//
// Closing the packet connection interrupts reception.
// Pending DNS lookups are cancelled before draining workers,
// including when the receive loop terminates unexpectedly.
func (s *dnsUDPService) serve(
	ctx context.Context,
	cancel context.CancelFunc,
) error {
	var workers sync.WaitGroup
	var dropped uint64

	defer func() {
		cancel()
		workers.Wait()

		if dropped != 0 {
			s.logger.Info(
				"service.capacity.summary",
				slog.String("reason", "capacity"),
				slog.Uint64("dropped_requests", dropped),
			)
		}
	}()

	buffer := make([]byte, maxIPv4UDPPayload)

	for {
		n, peer, err := s.conn.ReadFrom(buffer)
		if err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		select {
		case s.slots <- struct{}{}:

		default:
			dropped++
			continue
		}

		// Copy only admitted datagrams. The receive buffer can
		// be reused immediately without sharing mutable data.
		packet := append([]byte(nil), buffer[:n]...)

		workers.Go(func() {
			defer func() {
				<-s.slots
			}()

			if ctx.Err() != nil {
				return
			}

			response := resolveDNSUDPDatagram(packet, s.resolve)

			if response == nil || ctx.Err() != nil {
				return
			}

			payload, err := response.Pack()
			if err != nil {
				s.logger.Warn(
					"service.response.failed",
					slog.String("reason", "encode_failed"),
				)

				return
			}

			n, err := s.conn.WriteTo(payload, peer)
			if err != nil || n != len(payload) {
				if ctx.Err() == nil {
					s.logger.Warn(
						"service.response.failed",
						slog.String("reason", "write_failed"),
					)
				}
			}
		})
	}
}

// resolveDNSUDPDatagram applies the pinned DNS library's
// header admission rules before decoding the full message.
//
// Invalid or ignored messages never reach the resolver.
func resolveDNSUDPDatagram(
	packet []byte,
	resolve func(*dns.Msg) *dns.Msg,
) *dns.Msg {
	if len(packet) < dnsWireHeaderSize {
		return nil
	}

	header := dns.Header{
		Id:      binary.BigEndian.Uint16(packet[0:2]),
		Bits:    binary.BigEndian.Uint16(packet[2:4]),
		Qdcount: binary.BigEndian.Uint16(packet[4:6]),
		Ancount: binary.BigEndian.Uint16(packet[6:8]),
		Nscount: binary.BigEndian.Uint16(packet[8:10]),
		Arcount: binary.BigEndian.Uint16(packet[10:12]),
	}

	action := dns.DefaultMsgAcceptFunc(header)

	switch action {
	case dns.MsgAccept:
		request := new(dns.Msg)

		if err := request.Unpack(packet); err != nil {
			return dnsUDPErrorResponse(header, dns.MsgReject)
		}

		response := resolve(request)

		dnsproxy.PrepareResponse(request, response, true)

		return response

	case dns.MsgReject, dns.MsgRejectNotImplemented:
		return dnsUDPErrorResponse(header, action)

	default:
		// Includes response packets and other ignored messages.
		return nil
	}
}

// dnsUDPErrorResponse emits only a DNS error header rather than
// reflecting untrusted or partially decoded request sections.
func dnsUDPErrorResponse(
	header dns.Header,
	action dns.MsgAcceptAction,
) *dns.Msg {
	response := new(dns.Msg)

	response.Id = header.Id
	response.SetRcodeFormatError(response)

	response.RecursionDesired = header.Bits&0x0100 != 0
	response.CheckingDisabled = header.Bits&0x0010 != 0

	if action == dns.MsgRejectNotImplemented {
		response.Opcode = int(header.Bits>>11) & 0x0f
		response.Rcode = dns.RcodeNotImplemented
	}

	return response
}
