package dnsproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/miekg/dns"
)

const (
	DefaultLookupTimeout = 5 * time.Second
	LocalTTL             = 60
	ResolvedTTL          = 30
)

// Handler serves local records and resolves external
// address records through an injected host resolver.
type Handler struct {
	ctx       context.Context
	resolver  Resolver
	localName string
	localIP   net.IP
	timeout   time.Duration
	lookups   chan struct{}
}

// NewHandler creates a DNS handler.
func NewHandler(
	ctx context.Context,
	resolver Resolver,
	localName string,
	localIP net.IP,
	timeout time.Duration,
	maxLookups int,
) (*Handler, error) {
	if ctx == nil {
		return nil, fmt.Errorf("missing context")
	}

	if localName == "" {
		return nil, fmt.Errorf("missing local DNS name")
	}

	if _, valid := dns.IsDomainName(localName); !valid {
		return nil, fmt.Errorf("invalid local DNS name")
	}

	ip := localIP.To4()
	if ip == nil {
		return nil, fmt.Errorf("invalid local IPv4 address")
	}

	if timeout <= 0 {
		return nil, fmt.Errorf("invalid DNS lookup timeout")
	}

	if maxLookups <= 0 {
		return nil, fmt.Errorf("invalid DNS lookup capacity")
	}

	return &Handler{
		ctx:       ctx,
		resolver:  resolver,
		localName: dns.CanonicalName(localName),
		localIP:   append(net.IP(nil), ip...),
		timeout:   timeout,
		lookups:   make(chan struct{}, maxLookups),
	}, nil
}

// Resolve processes a DNS query and constructs its response.
func (h *Handler) Resolve(req *dns.Msg) *dns.Msg {
	response := new(dns.Msg)
	response.SetReply(req)

	response.Authoritative = false
	response.RecursionAvailable = h.resolver != nil

	if req.Opcode != dns.OpcodeQuery {
		response.Rcode = dns.RcodeNotImplemented
		return response
	}

	if len(req.Question) != 1 {
		response.Rcode = dns.RcodeFormatError
		return response
	}

	q := req.Question[0]

	if q.Qclass != dns.ClassINET {
		response.Rcode = dns.RcodeRefused
		return response
	}

	if dns.CanonicalName(q.Name) == h.localName {
		response.Authoritative = true

		if q.Qtype == dns.TypeA {
			response.Answer = append(
				response.Answer,
				&dns.A{
					Hdr: recordHeader(q, LocalTTL),
					A:   append(net.IP(nil), h.localIP...),
				},
			)
		}

		return response
	}

	if h.resolver == nil || !req.RecursionDesired {
		response.Rcode = dns.RcodeRefused
		return response
	}

	var network string

	switch q.Qtype {
	case dns.TypeA:
		network = "ip4"

	case dns.TypeAAAA:
		network = "ip6"

	default:
		response.Rcode = dns.RcodeNotImplemented
		return response
	}

	ctx, cancel := context.WithTimeout(h.ctx, h.timeout)
	defer cancel()

	select {
	case h.lookups <- struct{}{}:
		defer func() { <-h.lookups }()

	default:
		response.Rcode = dns.RcodeServerFailure
		return response
	}

	if ctx.Err() != nil {
		response.Rcode = dns.RcodeServerFailure
		return response
	}

	addresses, err := h.resolver.LookupIP(
		ctx,
		network,
		q.Name,
	)
	if err != nil {
		// The system resolver does not reliably distinguish
		// NXDOMAIN from the absence of a requested record type.
		// Avoid synthesizing authoritative negative answers.
		var dnsErr *net.DNSError

		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return response
		}

		response.Rcode = dns.RcodeServerFailure
		return response
	}

	seen := make(map[string]struct{})

	for _, address := range addresses {
		switch q.Qtype {
		case dns.TypeA:
			ip := address.To4()
			if ip == nil {
				continue
			}

			if _, exists := seen[ip.String()]; exists {
				continue
			}

			seen[ip.String()] = struct{}{}

			response.Answer = append(
				response.Answer,
				&dns.A{
					Hdr: recordHeader(q, ResolvedTTL),
					A:   ip,
				},
			)

		case dns.TypeAAAA:
			if address.To4() != nil {
				continue
			}

			ip := address.To16()
			if ip == nil {
				continue
			}

			if _, exists := seen[ip.String()]; exists {
				continue
			}

			seen[ip.String()] = struct{}{}

			response.Answer = append(
				response.Answer,
				&dns.AAAA{
					Hdr:  recordHeader(q, ResolvedTTL),
					AAAA: ip,
				},
			)
		}
	}

	return response
}

// recordHeader creates the header of an address record.
func recordHeader(q dns.Question, ttl uint32) dns.RR_Header {
	return dns.RR_Header{
		Name:   q.Name,
		Rrtype: q.Qtype,
		Class:  dns.ClassINET,
		Ttl:    ttl,
	}
}

// MaxUDPResponseSize limits UDP responses to avoid
// unnecessary IP fragmentation.
const MaxUDPResponseSize = 1232

// PrepareResponse prepares a DNS response for the
// underlying TCP or UDP transport.
func PrepareResponse(
	req *dns.Msg,
	response *dns.Msg,
	udp bool,
) {
	size := dns.MinMsgSize

	if opt := req.IsEdns0(); opt != nil {
		size = int(opt.UDPSize())

		if size < dns.MinMsgSize {
			size = dns.MinMsgSize
		}

		if size > MaxUDPResponseSize {
			size = MaxUDPResponseSize
		}

		response.SetEdns0(uint16(size), false)
	}

	if udp {
		response.Truncate(size)
	}

	response.Compress = true
}
