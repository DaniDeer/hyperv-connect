package networkprobe

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

func TestDNSProbeMaximumQueryName(t *testing.T) {
	name := strings.Join([]string{
		strings.Repeat("a", 63),
		strings.Repeat("b", 63),
		strings.Repeat("c", 63),
		strings.Repeat("d", 61),
	}, ".")

	if len(name) != 253 {
		t.Fatal("invalid maximum-length fixture")
	}

	wire, err := newDNSQuery(probeTestDNSID, name+".")
	if err != nil {
		t.Fatal(err)
	}

	var message dns.Msg

	if err := message.Unpack(wire); err != nil {
		t.Fatal(err)
	}

	if len(message.Question) != 1 ||
		message.Question[0].Name != name+"." {
		t.Fatal("maximum-length name changed")
	}
}

func TestDNSProbeResponseCaseInsensitive(t *testing.T) {
	message := probeDNSFixture()
	message.Question[0].Name = "EXAMPLE.INVALID."

	if err := validateDNSResponse(
		packProbeDNSFixture(t, message),
		probeDNSExpectation(),
	); err != nil {
		t.Fatal(err)
	}
}

func TestDNSProbeResponseAdditionalRecords(t *testing.T) {
	message := probeDNSFixture()

	message.Extra = []dns.RR{
		&dns.TXT{
			Hdr: dns.RR_Header{
				Name:   "example.invalid.",
				Rrtype: dns.TypeTXT,
				Class:  dns.ClassINET,
			},
			Txt: []string{"fixture"},
		},
	}

	if err := validateDNSResponse(
		packProbeDNSFixture(t, message),
		probeDNSExpectation(),
	); err != nil {
		t.Fatal(err)
	}
}

func TestDNSProbeResponseExtendedCode(t *testing.T) {
	message := probeDNSFixture()
	message.Rcode = 16
	message.SetEdns0(4096, false)

	wire := packProbeDNSFixture(t, message)

	if err := validateDNSResponse(
		wire,
		probeDNSExpectation(),
	); !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("extended response code accepted: %v", err)
	}
}

func TestDNSProbeResponseUnsupportedAddresses(t *testing.T) {
	wire := packProbeDNSFixture(t, probeDNSFixture())

	for _, address := range []string{
		"0.0.0.0",
		"224.0.0.1",
		"::ffff:192.0.2.10",
	} {
		expected := probeDNSExpectation()
		expected.address = netip.MustParseAddr(address)

		if err := validateDNSResponse(
			wire,
			expected,
		); !errors.Is(err, errInvalidDNSProbe) {
			t.Errorf("unsupported address %s: %v", address, err)
		}
	}
}

func TestDNSProbeResponseOversizedMessage(t *testing.T) {
	wire := make([]byte, dnsMaxWireSize+1)

	if err := validateDNSResponse(
		wire,
		probeDNSExpectation(),
	); !errors.Is(err, errInvalidDNSProbe) {
		t.Fatalf("oversized message accepted: %v", err)
	}
}
