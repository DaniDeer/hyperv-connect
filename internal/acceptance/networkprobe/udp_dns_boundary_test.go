package networkprobe

import (
	"context"
	"errors"
	"io"
	"math"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

type nativeDNSProbeTestResult struct {
	counters receipt.Counters
	err      error
}

func TestUDPDNSProbeNativeExchange(t *testing.T) {
	listener := newUDPProbeListener(t)
	completed := make(chan nativeDNSProbeTestResult, 1)

	go func() {
		var buffer [udpProbeMaxDatagramSize]byte

		n, peer, err := listener.ReadFrom(buffer[:])
		if err != nil {
			completed <- nativeDNSProbeTestResult{err: err}
			return
		}

		var request dns.Msg

		if err := request.Unpack(buffer[:n]); err != nil {
			completed <- nativeDNSProbeTestResult{err: err}
			return
		}

		response := new(dns.Msg)
		response.SetReply(&request)
		response.Rcode = dns.RcodeNameError

		wire, err := response.Pack()
		if err != nil {
			completed <- nativeDNSProbeTestResult{err: err}
			return
		}

		written, err := listener.WriteTo(wire, peer)
		if err == nil && written != len(wire) {
			err = io.ErrShortWrite
		}

		completed <- nativeDNSProbeTestResult{
			counters: receipt.Counters{
				SentDatagrams:     1,
				ReceivedDatagrams: 1,
				SentBytes:         int64(n),
				ReceivedBytes:     int64(written),
			},
			err: err,
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	source := netip.MustParseAddr("127.0.0.1")
	target := netip.MustParseAddrPort(listener.LocalAddr().String())

	conn, err := dialProbe(ctx, "udp4", source, target)
	if err != nil {
		t.Fatal(err)
	}

	closeProbeTestResource(t, conn)

	counters, err := exchangeUDPDNS(
		ctx,
		conn,
		"example.invalid",
		dns.RcodeNameError,
		netip.Addr{},
	)
	if err != nil {
		t.Fatal(err)
	}

	observed := <-completed

	if observed.err != nil {
		t.Fatal(observed.err)
	}

	if counters != observed.counters {
		t.Fatalf("native counters=%+v observed=%+v",
			counters, observed.counters)
	}
}

func TestUDPDNSProbeAccumulateZeroExchange(t *testing.T) {
	result, err := accumulateDNSExchange(
		probeDNSExchangeCounters(),
		receipt.Counters{},
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSCounters) {
		t.Fatalf("zero exchange accepted: %+v, %v", result, err)
	}
}

func TestUDPDNSProbeAccumulateMultipleExchanges(t *testing.T) {
	exchange := receipt.Counters{
		SentDatagrams:     2,
		ReceivedDatagrams: 2,
		SentBytes:         66,
		ReceivedBytes:     98,
	}

	result, err := accumulateDNSExchange(
		receipt.Counters{},
		exchange,
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSCounters) {
		t.Fatalf("multiple exchanges accepted as one: %+v, %v",
			result, err)
	}
}

func TestUDPDNSProbeAccumulateDatagramBoundary(t *testing.T) {
	current := receipt.Counters{
		SentDatagrams:     math.MaxInt64 - 1,
		ReceivedDatagrams: math.MaxInt64 - 1,
		SentBytes:         math.MaxInt64 - 1,
		ReceivedBytes:     math.MaxInt64 - 1,
	}

	exchange := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         1,
		ReceivedBytes:     1,
	}

	result, err := accumulateDNSExchange(current, exchange)

	expected := receipt.Counters{
		SentDatagrams:     math.MaxInt64,
		ReceivedDatagrams: math.MaxInt64,
		SentBytes:         math.MaxInt64,
		ReceivedBytes:     math.MaxInt64,
	}

	if err != nil || result != expected {
		t.Fatalf("maximum counter boundary: %+v, %v", result, err)
	}

	result, err = accumulateDNSExchange(result, exchange)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSCounters) {
		t.Fatalf("counter rollover accepted: %+v, %v", result, err)
	}
}

func TestUDPDNSProbeAccumulateMinimumSignedValue(t *testing.T) {
	current := receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         math.MinInt64,
		ReceivedBytes:     49,
	}

	result, err := accumulateDNSExchange(
		current,
		probeDNSExchangeCounters(),
	)

	if result != (receipt.Counters{}) ||
		!errors.Is(err, errInvalidDNSCounters) {
		t.Fatalf("minimum signed value accepted: %+v, %v", result, err)
	}
}
