package networkprobe

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

const probeTestDNSID = 0x1234

func TestDNSProbeQueryValid(t *testing.T) {
	expected := []byte{
		0x12, 0x34, 0x01, 0x00,
		0x00, 0x01, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
		0x07, 'e', 'x', 'a', 'm', 'p', 'l', 'e',
		0x07, 'i', 'n', 'v', 'a', 'l', 'i', 'd',
		0x00, 0x00, 0x01, 0x00, 0x01,
	}

	for _, name := range []string{
		"example.invalid",
		"example.invalid.",
		"EXAMPLE.INVALID.",
	} {
		message, err := newDNSQuery(probeTestDNSID, name)
		if err != nil {
			t.Errorf("query %q: %v", name, err)
			continue
		}

		if !bytes.Equal(message, expected) {
			t.Errorf("query %q: got %x, want %x", name, message, expected)
		}
	}
}

func TestDNSProbeQueryZeroTransaction(t *testing.T) {
	message, err := newDNSQuery(0, "example.invalid")
	if err != nil || len(message) < 12 {
		t.Fatalf("zero transaction ID: %x, %v", message, err)
	}

	if message[0] != 0 || message[1] != 0 {
		t.Fatal("transaction ID was modified")
	}
}

func TestDNSProbeQueryInvalid(t *testing.T) {
	for _, name := range []string{
		"",
		".",
		".example",
		"example..invalid",
		"example.invalid..",
		"invalid name",
		"_invalid.example",
		"-invalid.example",
		"invalid-.example",
		"example/invalid",
		strings.Repeat("a", 64) + ".invalid",
		strings.Repeat(strings.Repeat("a", 63)+".", 4),
	} {
		message, err := newDNSQuery(probeTestDNSID, name)

		if message != nil || !errors.Is(err, errInvalidDNSProbe) {
			t.Errorf("invalid query %q: %x, %v", name, message, err)
		}
	}
}

func probeDNSFixture() *dns.Msg {
	return &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:               probeTestDNSID,
			Response:         true,
			RecursionDesired: true,
		},
		Compress: true,
		Question: []dns.Question{
			{
				Name:   "example.invalid.",
				Qtype:  dns.TypeA,
				Qclass: dns.ClassINET,
			},
		},
		Answer: []dns.RR{
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   "example.invalid.",
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    60,
				},
				A: net.IPv4(192, 0, 2, 10),
			},
		},
	}
}

func packProbeDNSFixture(t *testing.T, message *dns.Msg) []byte {
	t.Helper()

	wire, err := message.Pack()
	if err != nil {
		t.Fatal(err)
	}

	return wire
}

func probeDNSExpectation() dnsExpectation {
	return dnsExpectation{
		transactionID: probeTestDNSID,
		name:          "example.invalid",
		address:       netip.MustParseAddr("192.0.2.10"),
	}
}

func TestDNSProbeResponseValid(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		message := probeDNSFixture()
		message.Compress = compressed

		wire := packProbeDNSFixture(t, message)

		if err := validateDNSResponse(wire, probeDNSExpectation()); err != nil {
			t.Errorf("compression %t: %v", compressed, err)
		}
	}
}

func TestDNSProbeResponseNegativeDNS(t *testing.T) {
	message := probeDNSFixture()
	message.Rcode = dns.RcodeNameError
	message.Answer = nil

	expected := probeDNSExpectation()
	expected.rcode = dns.RcodeNameError
	expected.address = netip.Addr{}

	if err := validateDNSResponse(
		packProbeDNSFixture(t, message),
		expected,
	); err != nil {
		t.Fatal(err)
	}
}

func TestDNSProbeResponseInvalid(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*dns.Msg)
	}{
		{
			"wrong transaction",
			func(m *dns.Msg) { m.Id++ },
		},
		{
			"not a response",
			func(m *dns.Msg) { m.Response = false },
		},
		{
			"truncated",
			func(m *dns.Msg) { m.Truncated = true },
		},
		{
			"wrong opcode",
			func(m *dns.Msg) { m.Opcode = dns.OpcodeStatus },
		},
		{
			"wrong rcode",
			func(m *dns.Msg) { m.Rcode = dns.RcodeServerFailure },
		},
		{
			"missing question",
			func(m *dns.Msg) { m.Question = nil },
		},
		{
			"duplicate question",
			func(m *dns.Msg) {
				m.Question = append(m.Question, m.Question[0])
			},
		},
		{
			"wrong question name",
			func(m *dns.Msg) {
				m.Question[0].Name = "different.invalid."
			},
		},
		{
			"wrong question type",
			func(m *dns.Msg) {
				m.Question[0].Qtype = dns.TypeAAAA
			},
		},
		{
			"wrong question class",
			func(m *dns.Msg) {
				m.Question[0].Qclass = dns.ClassCHAOS
			},
		},
		{
			"missing answer",
			func(m *dns.Msg) { m.Answer = nil },
		},
		{
			"wrong IPv4 address",
			func(m *dns.Msg) {
				m.Answer[0].(*dns.A).A = net.IPv4(192, 0, 2, 11)
			},
		},
		{
			"address only in authority section",
			func(m *dns.Msg) {
				m.Ns = m.Answer
				m.Answer = nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := probeDNSFixture()
			tt.mutate(message)

			err := validateDNSResponse(
				packProbeDNSFixture(t, message),
				probeDNSExpectation(),
			)

			if !errors.Is(err, errInvalidDNSProbe) {
				t.Fatalf("invalid response error = %v", err)
			}
		})
	}
}

func TestDNSProbeResponseBoundaries(t *testing.T) {
	wire := packProbeDNSFixture(t, probeDNSFixture())
	expected := probeDNSExpectation()

	for size := 0; size < len(wire); size++ {
		err := validateDNSResponse(wire[:size], expected)

		if !errors.Is(err, errInvalidDNSProbe) {
			t.Fatalf("truncated message %d: %v", size, err)
		}
	}

	trailing := append(bytes.Clone(wire), 0x00)

	if err := validateDNSResponse(trailing, expected); !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("trailing data accepted: %v", err)
	}

	cycle := bytes.Clone(wire)
	cycle[12] = 0xc0
	cycle[13] = 0x0c

	if err := validateDNSResponse(cycle, expected); !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("compression cycle accepted: %v", err)
	}
}

func TestDNSProbeResponseInvalidExpectation(t *testing.T) {
	wire := packProbeDNSFixture(t, probeDNSFixture())

	for _, expected := range []dnsExpectation{
		{},
		{
			transactionID: probeTestDNSID,
			name:          "example.invalid",
			rcode:         16,
		},
		{
			transactionID: probeTestDNSID,
			name:          "example.invalid",
			address:       netip.IPv6Loopback(),
		},
	} {
		if err := validateDNSResponse(wire, expected); !errors.Is(err, errInvalidDNSProbe) {
			t.Errorf("invalid expectation accepted: %v", err)
		}
	}
}
