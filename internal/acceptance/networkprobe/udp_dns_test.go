package networkprobe

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/netip"
	"syscall"
	"testing"

	"github.com/miekg/dns"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func probeDNSExchangeCounters() receipt.Counters {
	return receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         33,
		ReceivedBytes:     49,
	}
}

func exchangeProbeDNSFixture(
	ctx context.Context,
	conn *udpProbeTestConn,
	rcode uint8,
	address netip.Addr,
) (receipt.Counters, error) {
	return exchangeUDPDNSWith(
		ctx,
		conn,
		"example.invalid",
		rcode,
		address,
		bytes.NewReader([]byte{0x12, 0x34}),
	)
}

func TestUDPDNSProbeExchangeValid(t *testing.T) {
	wire := packProbeDNSFixture(t, probeDNSFixture())
	conn := &udpProbeTestConn{response: wire}

	counters, err := exchangeProbeDNSFixture(
		t.Context(),
		conn,
		dns.RcodeSuccess,
		netip.MustParseAddr("192.0.2.10"),
	)

	expected := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         int64(len(conn.request)),
		ReceivedBytes:     int64(len(wire)),
	}

	if err != nil ||
		counters != expected ||
		counters.SentBytes == 0 ||
		conn.writes != 1 ||
		conn.reads != 1 ||
		conn.closed != 0 {
		t.Fatalf("exchange: counters=%+v err=%v", counters, err)
	}

	var request dns.Msg

	if err := request.Unpack(conn.request); err != nil {
		t.Fatal(err)
	}

	if request.Id != probeTestDNSID ||
		request.Response ||
		!request.RecursionDesired ||
		len(request.Question) != 1 {
		t.Fatal("invalid DNS exchange query")
	}
}

func TestUDPDNSProbeExchangeNegativeDNS(t *testing.T) {
	message := probeDNSFixture()
	message.Rcode = dns.RcodeNameError
	message.Answer = nil

	wire := packProbeDNSFixture(t, message)
	conn := &udpProbeTestConn{response: wire}

	counters, err := exchangeProbeDNSFixture(
		t.Context(),
		conn,
		dns.RcodeNameError,
		netip.Addr{},
	)

	if err != nil ||
		counters.SentDatagrams != 1 ||
		counters.ReceivedDatagrams != 1 ||
		counters.SentBytes != int64(len(conn.request)) ||
		counters.ReceivedBytes != int64(len(wire)) {
		t.Fatalf("negative DNS exchange: %+v, %v", counters, err)
	}
}

func TestUDPDNSProbeExchangeZeroTransaction(t *testing.T) {
	message := probeDNSFixture()
	message.Id = 0

	conn := &udpProbeTestConn{
		response: packProbeDNSFixture(t, message),
	}

	counters, err := exchangeUDPDNSWith(
		t.Context(),
		conn,
		"example.invalid",
		dns.RcodeSuccess,
		netip.MustParseAddr("192.0.2.10"),
		bytes.NewReader([]byte{0, 0}),
	)

	if err != nil || counters.ReceivedDatagrams != 1 {
		t.Fatalf("zero transaction exchange: %+v, %v", counters, err)
	}
}

func TestUDPDNSProbeExchangeInvalidResponse(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*dns.Msg)
	}{
		{
			"wrong transaction",
			func(m *dns.Msg) { m.Id++ },
		},
		{
			"wrong response code",
			func(m *dns.Msg) { m.Rcode = dns.RcodeServerFailure },
		},
		{
			"missing answer",
			func(m *dns.Msg) { m.Answer = nil },
		},
		{
			"truncated response",
			func(m *dns.Msg) { m.Truncated = true },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := probeDNSFixture()
			tt.mutate(message)

			conn := &udpProbeTestConn{
				response: packProbeDNSFixture(t, message),
			}

			counters, err := exchangeProbeDNSFixture(
				t.Context(),
				conn,
				dns.RcodeSuccess,
				netip.MustParseAddr("192.0.2.10"),
			)

			if counters != (receipt.Counters{}) ||
				!errors.Is(err, errInvalidDNSProbe) ||
				conn.writes != 1 || conn.reads != 1 {
				t.Fatalf("invalid response: %+v, %v", counters, err)
			}
		})
	}
}

func TestUDPDNSProbeExchangeNetworkError(t *testing.T) {
	for _, expected := range []error{
		syscall.ECONNREFUSED,
		context.DeadlineExceeded,
		errProbeSocketTestFailure,
	} {
		conn := &udpProbeTestConn{readErr: expected}

		counters, err := exchangeProbeDNSFixture(
			t.Context(),
			conn,
			dns.RcodeSuccess,
			netip.MustParseAddr("192.0.2.10"),
		)

		if counters != (receipt.Counters{}) ||
			!errors.Is(err, expected) ||
			conn.writes != 1 {
			t.Errorf("failed exchange: %+v, %v", counters, err)
		}
	}
}

func TestUDPDNSProbeExchangeInsufficientEntropy(t *testing.T) {
	conn := &udpProbeTestConn{}

	counters, err := exchangeUDPDNSWith(
		t.Context(),
		conn,
		"example.invalid",
		0,
		netip.Addr{},
		bytes.NewReader([]byte{1}),
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSProbe) ||
		conn.writes != 0 || conn.reads != 0 {
		t.Fatalf("insufficient entropy: %+v, %v", counters, err)
	}
}

func TestUDPDNSProbeExchangeInvalidExpectation(t *testing.T) {
	conn := &udpProbeTestConn{}
	entropy := bytes.NewReader([]byte{0x12, 0x34})

	counters, err := exchangeUDPDNSWith(
		t.Context(),
		conn,
		"example.invalid",
		16,
		netip.Addr{},
		entropy,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSProbe) ||
		entropy.Len() != 2 ||
		conn.writes != 0 || conn.reads != 0 {
		t.Fatalf("invalid expectation: %+v, %v", counters, err)
	}
}

func TestUDPDNSProbeExchangeCancelled(t *testing.T) {
	conn := &udpProbeTestConn{}
	entropy := bytes.NewReader([]byte{0x12, 0x34})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	counters, err := exchangeUDPDNSWith(
		ctx,
		conn,
		"example.invalid",
		0,
		netip.Addr{},
		entropy,
	)

	if counters != (receipt.Counters{}) ||
		!errors.Is(err, context.Canceled) ||
		entropy.Len() != 2 ||
		conn.writes != 0 {
		t.Fatalf("cancelled exchange: %+v, %v", counters, err)
	}
}

func TestUDPDNSProbeAccumulateValid(t *testing.T) {
	exchange := probeDNSExchangeCounters()

	first, err := accumulateDNSExchange(receipt.Counters{}, exchange)
	if err != nil || first != exchange {
		t.Fatalf("first exchange: %+v, %v", first, err)
	}

	second, err := accumulateDNSExchange(first, exchange)

	expected := receipt.Counters{
		SentDatagrams:     2,
		ReceivedDatagrams: 2,
		SentBytes:         66,
		ReceivedBytes:     98,
	}

	if err != nil || second != expected || first != exchange {
		t.Fatalf("accumulated exchanges: %+v, %v", second, err)
	}
}

func TestUDPDNSProbeAccumulateIntegerBoundary(t *testing.T) {
	exchange := probeDNSExchangeCounters()

	current := receipt.Counters{
		SentDatagrams:     10,
		ReceivedDatagrams: 10,
		SentBytes:         math.MaxInt64 - exchange.SentBytes,
		ReceivedBytes:     math.MaxInt64 - exchange.ReceivedBytes,
	}

	result, err := accumulateDNSExchange(current, exchange)

	if err != nil ||
		result.SentDatagrams != 11 ||
		result.ReceivedDatagrams != 11 ||
		result.SentBytes != math.MaxInt64 ||
		result.ReceivedBytes != math.MaxInt64 {
		t.Fatalf("counter boundary: %+v, %v", result, err)
	}
}

func TestUDPDNSProbeAccumulateOverflow(t *testing.T) {
	exchange := probeDNSExchangeCounters()

	tests := []receipt.Counters{
		{
			SentDatagrams:     math.MaxInt64,
			ReceivedDatagrams: math.MaxInt64,
			SentBytes:         math.MaxInt64,
			ReceivedBytes:     math.MaxInt64,
		},
		{
			SentDatagrams:     10,
			ReceivedDatagrams: 10,
			SentBytes:         math.MaxInt64,
			ReceivedBytes:     1000,
		},
		{
			SentDatagrams:     10,
			ReceivedDatagrams: 10,
			SentBytes:         1000,
			ReceivedBytes:     math.MaxInt64,
		},
	}

	for _, current := range tests {
		original := current

		result, err := accumulateDNSExchange(current, exchange)

		if result != (receipt.Counters{}) ||
			!errors.Is(err, errInvalidDNSCounters) ||
			current != original {
			t.Errorf("overflow accepted: %+v, %v", result, err)
		}
	}
}

func TestUDPDNSProbeAccumulateInvalid(t *testing.T) {
	valid := probeDNSExchangeCounters()

	for _, invalid := range []receipt.Counters{
		{SentDatagrams: 1},
		{SentBytes: 33, ReceivedBytes: 49},
		{
			SentDatagrams:     2,
			ReceivedDatagrams: 1,
			SentBytes:         33,
			ReceivedBytes:     49,
		},
		{
			SentDatagrams:     1,
			ReceivedDatagrams: 1,
			SentBytes:         -1,
			ReceivedBytes:     49,
		},
	} {
		for _, pair := range [][2]receipt.Counters{
			{invalid, valid},
			{valid, invalid},
		} {
			result, err := accumulateDNSExchange(pair[0], pair[1])

			if result != (receipt.Counters{}) ||
				!errors.Is(err, errInvalidDNSCounters) {
				t.Errorf("invalid counters accepted: %+v, %v", result, err)
			}
		}
	}
}
