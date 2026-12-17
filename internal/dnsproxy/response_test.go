package dnsproxy

import (
	"fmt"
	"net"
	"testing"

	"github.com/miekg/dns"
)

// newLargeDNSResponse creates a response that exceeds
// both the traditional DNS UDP limit and our EDNS0 limit.
func newLargeDNSResponse(req *dns.Msg) *dns.Msg {
	response := new(dns.Msg)
	response.SetReply(req)

	for i := 1; i <= 200; i++ {
		response.Answer = append(
			response.Answer,
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   req.Question[0].Name,
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    ResolvedTTL,
				},
				A: net.ParseIP(
					fmt.Sprintf("192.0.2.%d", i),
				).To4(),
			},
		)
	}

	return response
}

func TestUDPResponseTruncation(t *testing.T) {
	tests := []struct {
		name      string
		ednsSize  uint16
		wantLimit int
	}{
		{
			name:      "traditional DNS",
			wantLimit: 512,
		},
		{
			name:      "small EDNS0 buffer",
			ednsSize:  256,
			wantLimit: 512,
		},
		{
			name:      "EDNS0 buffer",
			ednsSize:  1024,
			wantLimit: 1024,
		},
		{
			name:      "maximum supported buffer",
			ednsSize:  1232,
			wantLimit: 1232,
		},
		{
			name:      "oversized EDNS0 buffer",
			ednsSize:  4096,
			wantLimit: 1232,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := new(dns.Msg).SetQuestion(
				"example.test.",
				dns.TypeA,
			)

			if tt.ednsSize != 0 {
				req.SetEdns0(tt.ednsSize, false)
			}

			response := newLargeDNSResponse(req)

			PrepareResponse(req, response, true)

			if !response.Truncated {
				t.Fatal("expected truncated UDP response")
			}

			wire, err := response.Pack()
			if err != nil {
				t.Fatal(err)
			}

			if len(wire) > tt.wantLimit {
				t.Fatalf(
					"response size: got %d, limit %d",
					len(wire),
					tt.wantLimit,
				)
			}

			if tt.ednsSize != 0 {
				opt := response.IsEdns0()
				if opt == nil {
					t.Fatal("missing EDNS0 response")
				}

				if int(opt.UDPSize()) != tt.wantLimit {
					t.Fatalf(
						"EDNS0 size: got %d, want %d",
						opt.UDPSize(),
						tt.wantLimit,
					)
				}
			} else if response.IsEdns0() != nil {
				t.Fatal("unexpected EDNS0 response")
			}
		})
	}
}

func TestTCPResponsePreservesAllRecords(t *testing.T) {
	req := new(dns.Msg).SetQuestion(
		"example.test.",
		dns.TypeA,
	)

	response := newLargeDNSResponse(req)
	expected := len(response.Answer)

	PrepareResponse(req, response, false)

	if response.Truncated {
		t.Fatal("TCP response unexpectedly truncated")
	}

	if len(response.Answer) != expected {
		t.Fatalf(
			"answer count: got %d, want %d",
			len(response.Answer),
			expected,
		)
	}

	wire, err := response.Pack()
	if err != nil {
		t.Fatal(err)
	}

	if len(wire) <= 1232 {
		t.Fatal("test response is not sufficiently large")
	}
}

func TestSmallUDPResponseRemainsComplete(t *testing.T) {
	req := new(dns.Msg).SetQuestion(
		"example.test.",
		dns.TypeA,
	)

	response := newLargeDNSResponse(req)
	response.Answer = response.Answer[:1]

	PrepareResponse(req, response, true)

	if response.Truncated {
		t.Fatal("small response unexpectedly truncated")
	}

	if len(response.Answer) != 1 {
		t.Fatal("small response lost its answer")
	}

	wire, err := response.Pack()
	if err != nil {
		t.Fatal(err)
	}

	if len(wire) > 512 {
		t.Fatal("small response exceeds UDP limit")
	}
}
