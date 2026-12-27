package networkprobe

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"

	"github.com/miekg/dns"
)

const (
	dnsHeaderSize  = 12
	dnsMaxWireSize = 65535
)

var errInvalidDNSProbe = errors.New("network probe: invalid DNS message")

type dnsExpectation struct {
	transactionID uint16
	name          string
	rcode         uint8
	address       netip.Addr
}

// canonicalDNSName validates an ASCII probe name and returns
// its canonical, fully qualified representation.
func canonicalDNSName(name string) (string, bool) {
	name = strings.TrimSuffix(name, ".")

	if len(name) == 0 || len(name) > 253 {
		return "", false
	}

	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "", false
		}

		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}

		for i := 0; i < len(label); i++ {
			c := label[i]

			if (c >= 'a' && c <= 'z') ||
				(c >= 'A' && c <= 'Z') ||
				(c >= '0' && c <= '9') ||
				c == '-' {
				continue
			}

			return "", false
		}
	}

	return strings.ToLower(name) + ".", true
}

// newDNSQuery creates a recursive IPv4 address query with
// the supplied transaction identity.
func newDNSQuery(transactionID uint16, name string) ([]byte, error) {
	canonical, ok := canonicalDNSName(name)
	if !ok {
		return nil, errInvalidDNSProbe
	}

	message := dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:               transactionID,
			RecursionDesired: true,
		},
		Question: []dns.Question{
			{
				Name:   canonical,
				Qtype:  dns.TypeA,
				Qclass: dns.ClassINET,
			},
		},
	}

	wire, err := message.Pack()
	if err != nil {
		return nil, errInvalidDNSProbe
	}

	return wire, nil
}

func (expected dnsExpectation) valid() bool {
	_, ok := canonicalDNSName(expected.name)
	if !ok || expected.rcode > 15 {
		return false
	}

	if !expected.address.IsValid() {
		return true
	}

	return expected.address.Is4() &&
		!expected.address.IsUnspecified() &&
		!expected.address.IsMulticast()
}

// validDNSHeader verifies the response identity and supported
// DNS response semantics before decoding variable-length data.
func validDNSHeader(message []byte, expected dnsExpectation) bool {
	if len(message) < dnsHeaderSize ||
		len(message) > dnsMaxWireSize {
		return false
	}

	if binary.BigEndian.Uint16(message[:2]) != expected.transactionID {
		return false
	}

	flags := binary.BigEndian.Uint16(message[2:4])

	return flags&0x8000 != 0 &&
		flags&0x0200 == 0 &&
		flags&0x7800 == 0 &&
		flags&0x000f == uint16(expected.rcode) &&
		binary.BigEndian.Uint16(message[4:6]) == 1
}

func validateDNSQuestion(message []byte, name string) (int, error) {
	question, offset, err := dns.UnpackDomainName(
		message,
		dnsHeaderSize,
	)
	if err != nil ||
		offset < dnsHeaderSize ||
		offset > len(message)-4 {
		return 0, errInvalidDNSProbe
	}

	canonical, ok := canonicalDNSName(name)

	if !ok || !strings.EqualFold(question, canonical) {
		return 0, errInvalidDNSProbe
	}

	if binary.BigEndian.Uint16(message[offset:offset+2]) != dns.TypeA ||
		binary.BigEndian.Uint16(message[offset+2:offset+4]) != dns.ClassINET {
		return 0, errInvalidDNSProbe
	}

	return offset + 4, nil
}

// validateDNSResponse checks the complete wire message without
// opening sockets or retaining mutable protocol state.
func validateDNSResponse(message []byte, expected dnsExpectation) error {
	if !expected.valid() || !validDNSHeader(message, expected) {
		return errInvalidDNSProbe
	}

	offset, err := validateDNSQuestion(message, expected.name)
	if err != nil {
		return err
	}

	answers := int(binary.BigEndian.Uint16(message[6:8]))
	authorities := int(binary.BigEndian.Uint16(message[8:10]))
	additional := int(binary.BigEndian.Uint16(message[10:12]))

	return validateDNSRecords(
		message,
		offset,
		answers,
		answers+authorities+additional,
		expected.address,
	)
}

// validateDNSRecords decodes every declared resource record
// and rejects incomplete or unconsumed wire data.
func validateDNSRecords(
	message []byte,
	offset int,
	answers int,
	total int,
	expectedAddress netip.Addr,
) error {
	found := !expectedAddress.IsValid()

	for i := 0; i < total; i++ {
		if offset >= len(message) {
			return errInvalidDNSProbe
		}

		record, next, err := dns.UnpackRR(message, offset)

		if err != nil ||
			record == nil ||
			next <= offset ||
			next > len(message) {
			return errInvalidDNSProbe
		}

		offset = next

		header := record.Header()

		// The profile contract supports only the base 4-bit RCODE.
		if header.Rrtype == dns.TypeOPT && header.Ttl>>24 != 0 {
			return errInvalidDNSProbe
		}

		if header.Rrtype != dns.TypeA ||
			header.Class != dns.ClassINET {
			continue
		}

		addressRecord, ok := record.(*dns.A)
		if !ok || header.Rdlength != 4 {
			return errInvalidDNSProbe
		}

		address, ok := netip.AddrFromSlice(addressRecord.A.To4())
		if !ok {
			return errInvalidDNSProbe
		}

		if i < answers && address == expectedAddress {
			found = true
		}
	}

	if !found || offset != len(message) {
		return errInvalidDNSProbe
	}

	return nil
}
