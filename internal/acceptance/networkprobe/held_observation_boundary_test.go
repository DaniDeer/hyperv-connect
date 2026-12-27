package networkprobe

import (
	"context"
	"errors"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestHeldObservationBindingInvalidCurrentCounters(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.flow.counters = receipt.Counters{}

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, errInvalidDNSCounters) ||
		f.udpObservations != 0 ||
		f.flow.Counters() != (receipt.Counters{}) {
		t.Fatalf(
			"invalid current counters: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingInvalidDNSCode(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	f.flow.rcode = 16

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, errInvalidDNSProbe) ||
		f.udpObservations != 0 ||
		f.flow.Counters() != before {
		t.Fatalf(
			"invalid DNS code: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingMissingOwnedSocket(t *testing.T) {
	for _, missingTCP := range []bool{false, true} {
		f := newHeldObservationTestFixture(t)

		if missingTCP {
			f.flow.tcp = nil
		} else {
			f.flow.udp = nil
		}

		closed, tcpErr := f.flow.pollTCPWith(
			t.Context(),
			heldTCPPollWindow,
			f.poll,
		)

		unavailable, udpErr := f.flow.observeUDPWith(
			t.Context(),
			f.observe,
		)

		if closed ||
			unavailable ||
			!errors.Is(tcpErr, errInvalidProbeSocket) ||
			!errors.Is(udpErr, errInvalidProbeSocket) ||
			f.tcpPolls != 0 ||
			f.udpObservations != 0 {
			t.Fatalf(
				"incomplete ownership: tcp=%v udp=%v",
				tcpErr, udpErr,
			)
		}
	}
}

func TestHeldObservationBindingCombinedTCPFailure(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel
	f.tcpClosed = true
	f.tcpErr = errHeldObservationTestFailure

	closed, err := f.flow.pollTCPWith(
		ctx,
		heldTCPPollWindow,
		f.poll,
	)

	if closed ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, errHeldObservationTestFailure) {
		t.Fatalf(
			"combined TCP failure: closed=%v err=%v",
			closed, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingCombinedUDPFailure(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.cancel = cancel
	f.udpUnavailable = true
	f.udpErr = errHeldObservationTestFailure

	before := f.flow.Counters()

	unavailable, err := f.flow.observeUDPWith(
		ctx,
		f.observe,
	)

	if unavailable ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, errHeldObservationTestFailure) ||
		f.flow.Counters() != before {
		t.Fatalf(
			"combined UDP failure: unavailable=%v err=%v",
			unavailable, err,
		)
	}

	f.assertOwned()
}

func TestHeldObservationBindingRepeatedOutcomes(t *testing.T) {
	f := newHeldObservationTestFixture(t)

	for range 3 {
		unavailable, err := f.flow.observeUDPWith(
			t.Context(),
			f.observe,
		)

		if err != nil || unavailable {
			t.Fatalf(
				"successful exchange: unavailable=%v err=%v",
				unavailable, err,
			)
		}
	}

	expected := receipt.Counters{
		SentDatagrams:     4,
		ReceivedDatagrams: 4,
		SentBytes:         132,
		ReceivedBytes:     196,
	}

	if f.flow.Counters() != expected {
		t.Fatalf("accumulated counters=%+v expected=%+v",
			f.flow.Counters(), expected)
	}

	f.tcpClosed = true

	closed, err := f.flow.pollTCPWith(
		t.Context(),
		heldTCPPollWindow,
		f.poll,
	)

	if err != nil || !closed {
		t.Fatalf("terminal TCP observation: closed=%v err=%v",
			closed, err)
	}

	f.udpUnavailable = true
	f.udpCounters = receipt.Counters{}

	unavailable, err := f.flow.observeUDPWith(
		t.Context(),
		f.observe,
	)

	if err != nil ||
		!unavailable ||
		f.udpObservations != 4 ||
		f.tcpPolls != 1 ||
		f.flow.Counters() != expected {
		t.Fatalf(
			"terminal UDP observation: counters=%+v unavailable=%v err=%v",
			f.flow.Counters(), unavailable, err,
		)
	}

	f.assertOwned()

	if err := f.flow.Close(); err != nil {
		t.Fatal(err)
	}

	if f.tcp.closes != 1 ||
		f.udp.closes != 1 ||
		f.flow.Counters() != expected {
		t.Fatal("terminal observation changed release contract")
	}
}
