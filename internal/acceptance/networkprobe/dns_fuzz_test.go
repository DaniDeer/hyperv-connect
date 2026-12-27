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

func FuzzDNSProbeQuery(f *testing.F) {
	f.Add(uint16(0), "example.invalid")
	f.Add(uint16(65535), "EXAMPLE.INVALID.")
	f.Add(uint16(1), "")
	f.Add(uint16(2), "example..invalid")
	f.Add(uint16(3), strings.Repeat("a", 64)+".invalid")
	f.Add(uint16(4), "invalid\x00name")
	f.Add(uint16(5), "example/invalid")

	f.Fuzz(func(t *testing.T, id uint16, name string) {
		wire, err := newDNSQuery(id, name)

		if err != nil {
			if wire != nil || !errors.Is(err, errInvalidDNSProbe) {
				t.Fatalf("unexpected rejected query result: %v", err)
			}

			return
		}

		var message dns.Msg

		if err := message.Unpack(wire); err != nil {
			t.Fatalf("generated invalid DNS message: %v", err)
		}

		if message.Id != id ||
			message.Response ||
			!message.RecursionDesired ||
			message.Opcode != dns.OpcodeQuery ||
			len(message.Question) != 1 ||
			len(message.Answer) != 0 ||
			len(message.Ns) != 0 ||
			len(message.Extra) != 0 {
			t.Fatal("generated query violated header contract")
		}

		question := message.Question[0]
		expected := strings.ToLower(strings.TrimSuffix(name, ".")) + "."

		if question.Name != expected ||
			question.Qtype != dns.TypeA ||
			question.Qclass != dns.ClassINET {
			t.Fatal("generated query violated question contract")
		}

		reencoded, err := message.Pack()
		if err != nil || !bytes.Equal(wire, reencoded) {
			t.Fatal("generated query is not canonically encoded")
		}
	})
}

func FuzzDNSProbeResponse(f *testing.F) {
	message := probeDNSFixture()

	valid, err := message.Pack()
	if err != nil {
		f.Fatal(err)
	}

	f.Add(valid, false)
	f.Add(valid[:11], false)
	f.Add(bytes.Clone(valid[:len(valid)-1]), false)
	f.Add(append(bytes.Clone(valid), 0x00), false)
	f.Add([]byte{}, false)

	cycle := bytes.Clone(valid)
	cycle[12] = 0xc0
	cycle[13] = 0x0c

	f.Add(cycle, false)

	message.Rcode = dns.RcodeNameError
	message.Answer = nil

	negative, err := message.Pack()
	if err != nil {
		f.Fatal(err)
	}

	f.Add(negative, true)

	f.Fuzz(func(t *testing.T, wire []byte, negative bool) {
		expected := probeDNSExpectation()

		if negative {
			expected.rcode = dns.RcodeNameError
			expected.address = netip.Addr{}
		}

		original := bytes.Clone(wire)
		err := validateDNSResponse(wire, expected)

		if !bytes.Equal(wire, original) {
			t.Fatal("DNS validator modified the supplied message")
		}

		if err != nil {
			if !errors.Is(err, errInvalidDNSProbe) {
				t.Fatalf("unexpected validation error: %v", err)
			}

			return
		}

		verifyAcceptedDNSMessage(t, wire, expected)

		trailing := append(bytes.Clone(wire), 0x00)

		if validateDNSResponse(trailing, expected) == nil {
			t.Fatal("trailing data accepted after valid response")
		}

		if validateDNSResponse(wire[:len(wire)-1], expected) == nil {
			t.Fatal("truncated valid response accepted")
		}

		wrongID := bytes.Clone(wire)
		wrongID[0] ^= 0x01

		if validateDNSResponse(wrongID, expected) == nil {
			t.Fatal("response with changed transaction ID accepted")
		}
	})
}

func verifyAcceptedDNSMessage(
	t *testing.T,
	wire []byte,
	expected dnsExpectation,
) {
	t.Helper()

	var message dns.Msg

	if err := message.Unpack(wire); err != nil {
		t.Fatalf("accepted malformed DNS message: %v", err)
	}

	if message.Id != expected.transactionID ||
		!message.Response ||
		message.Truncated ||
		message.Opcode != dns.OpcodeQuery ||
		message.Rcode != int(expected.rcode) ||
		len(message.Question) != 1 {
		t.Fatal("accepted invalid DNS response header")
	}

	question := message.Question[0]

	if !strings.EqualFold(question.Name, expected.name+".") ||
		question.Qtype != dns.TypeA ||
		question.Qclass != dns.ClassINET {
		t.Fatal("accepted invalid DNS question")
	}

	if !expected.address.IsValid() {
		return
	}

	for _, record := range message.Answer {
		address, ok := record.(*dns.A)

		if ok &&
			address.Hdr.Class == dns.ClassINET &&
			address.A.Equal(net.IP(expected.address.AsSlice())) {
			return
		}
	}

	t.Fatal("accepted response missing expected IPv4 answer")
}
