package shutdown

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func guestShutdownBoundaryAuthorization() receipt.Receipt {
	return receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: strings.Repeat("1", 32),
	}
}

func guestShutdownBoundaryCounters() receipt.Counters {
	return receipt.Counters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         33,
		ReceivedBytes:     41,
	}
}

func guestShutdownBoundaryStopped(runID string) receipt.Receipt {
	return receipt.Receipt{
		Kind:          receipt.HostStopped,
		RunID:         runID,
		ConsoleSHA256: strings.Repeat("a", 64),
	}
}

func requireGuestShutdownBoundarySuccess(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("unexpected shutdown failure: %v", err)
	}
}

func roundTripGuestShutdownBoundaryReceipt(
	t *testing.T,
	value receipt.Receipt,
) receipt.Receipt {
	t.Helper()

	line, err := receipt.Encode(value)
	requireGuestShutdownBoundarySuccess(t, err)

	decoded, err := receipt.Parse(line)
	requireGuestShutdownBoundarySuccess(t, err)

	if decoded != value {
		t.Fatalf("receipt changed during wire round trip: %+v", decoded)
	}

	return decoded
}

func prepareGuestShutdownBoundaryTransport(
	t *testing.T,
) (*Guest, receipt.Receipt, receipt.Receipt) {
	t.Helper()

	guest := NewGuest()

	authorization := roundTripGuestShutdownBoundaryReceipt(
		t,
		guestShutdownBoundaryAuthorization(),
	)

	requireGuestShutdownBoundarySuccess(
		t,
		guest.AcceptAuthorization(authorization),
	)

	ready, err := guest.FlowsAdmitted(
		guestShutdownBoundaryCounters(),
	)
	requireGuestShutdownBoundarySuccess(t, err)

	requireGuestShutdownBoundarySuccess(
		t,
		guest.ReadyPublished(
			roundTripGuestShutdownBoundaryReceipt(t, ready),
		),
	)

	stopped := roundTripGuestShutdownBoundaryReceipt(
		t,
		guestShutdownBoundaryStopped(authorization.RunID),
	)

	requireGuestShutdownBoundarySuccess(
		t,
		guest.AcceptHostStopped(stopped),
	)

	if guest.State() != GuestVerifyTransportLoss {
		t.Fatalf("unexpected transport observation state: %v", guest.State())
	}

	return guest, ready, stopped
}

func completeGuestShutdownBoundaryTransport(
	t *testing.T,
	guest *Guest,
	counters receipt.Counters,
) receipt.Receipt {
	t.Helper()

	requireGuestShutdownBoundarySuccess(
		t,
		guest.TransportLossObserved(counters),
	)

	if guest.State() != GuestReleaseSockets {
		t.Fatalf("unexpected socket release state: %v", guest.State())
	}

	requireGuestShutdownBoundarySuccess(t, guest.SocketsReleased())

	if guest.State() != GuestStopService {
		t.Fatalf("unexpected service shutdown state: %v", guest.State())
	}

	completion, err := guest.ServiceStopped()
	requireGuestShutdownBoundarySuccess(t, err)

	if guest.State() != GuestPublishCompletion {
		t.Fatalf("unexpected completion publication state: %v", guest.State())
	}

	return completion
}

func TestGuestShutdownUnchangedExchangeCounters(t *testing.T) {
	guest, ready, stopped := prepareGuestShutdownBoundaryTransport(t)

	completion := completeGuestShutdownBoundaryTransport(
		t,
		guest,
		ready.Counters,
	)

	requireGuestShutdownBoundarySuccess(
		t,
		receipt.ValidateCompletion(ready, stopped, completion),
	)

	if completion.Counters != ready.Counters {
		t.Fatalf("completion counters changed: %+v", completion.Counters)
	}

	requireGuestShutdownBoundarySuccess(
		t,
		guest.CompletionPublished(
			roundTripGuestShutdownBoundaryReceipt(t, completion),
		),
	)

	if guest.State() != GuestCompleted {
		t.Fatalf("guest did not complete: %v", guest.State())
	}
}

func TestGuestShutdownMaximumExchangeCounters(t *testing.T) {
	guest, ready, stopped := prepareGuestShutdownBoundaryTransport(t)

	counters := receipt.Counters{
		SentDatagrams:     math.MaxInt64,
		ReceivedDatagrams: math.MaxInt64,
		SentBytes:         math.MaxInt64,
		ReceivedBytes:     math.MaxInt64,
	}

	completion := completeGuestShutdownBoundaryTransport(
		t,
		guest,
		counters,
	)

	if completion.Counters != counters {
		t.Fatalf("maximum counters changed: %+v", completion.Counters)
	}

	requireGuestShutdownBoundarySuccess(
		t,
		receipt.ValidateCompletion(ready, stopped, completion),
	)

	requireGuestShutdownBoundarySuccess(
		t,
		guest.CompletionPublished(
			roundTripGuestShutdownBoundaryReceipt(t, completion),
		),
	)
}

func TestGuestShutdownIndependentRuns(t *testing.T) {
	first := NewGuest()
	second := NewGuest()

	firstAuthorization := guestShutdownBoundaryAuthorization()
	secondAuthorization := firstAuthorization
	secondAuthorization.RunID = strings.Repeat("2", 32)

	requireGuestShutdownBoundarySuccess(
		t,
		first.AcceptAuthorization(firstAuthorization),
	)
	requireGuestShutdownBoundarySuccess(
		t,
		second.AcceptAuthorization(secondAuthorization),
	)

	counters := guestShutdownBoundaryCounters()

	firstReady, err := first.FlowsAdmitted(counters)
	requireGuestShutdownBoundarySuccess(t, err)

	secondReady, err := second.FlowsAdmitted(counters)
	requireGuestShutdownBoundarySuccess(t, err)

	if firstReady.RunID != firstAuthorization.RunID ||
		secondReady.RunID != secondAuthorization.RunID {
		t.Fatal("independent run identities changed")
	}

	if err := first.ReadyPublished(secondReady); !errors.Is(
		err,
		ErrInvalidReceipt,
	) {
		t.Fatalf("foreign readiness receipt accepted: %v", err)
	}

	if first.State() != GuestFailed {
		t.Fatalf("foreign receipt did not invalidate first run: %v", first.State())
	}

	requireGuestShutdownBoundarySuccess(
		t,
		second.ReadyPublished(secondReady),
	)

	if second.State() != GuestAwaitHostShutdown {
		t.Fatalf("independent run was affected: %v", second.State())
	}
}

func TestGuestShutdownRejectedReceiptTerminal(t *testing.T) {
	guest := NewGuest()

	if err := guest.AcceptAuthorization(receipt.Receipt{}); !errors.Is(
		err,
		ErrInvalidReceipt,
	) {
		t.Fatalf("invalid authorization accepted: %v", err)
	}

	if err := guest.AcceptAuthorization(
		guestShutdownBoundaryAuthorization(),
	); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("failed run accepted valid authorization: %v", err)
	}

	if guest.State() != GuestFailed {
		t.Fatalf("failed run changed terminal state: %v", guest.State())
	}
}

func TestGuestShutdownCompletionValueOwnership(t *testing.T) {
	guest, ready, stopped := prepareGuestShutdownBoundaryTransport(t)

	original := completeGuestShutdownBoundaryTransport(
		t,
		guest,
		ready.Counters,
	)

	returned := original
	returned.Counters.ReceivedBytes++
	returned.ConsoleSHA256 = strings.Repeat("b", 64)

	if returned == original {
		t.Fatal("completion mutation fixture is ineffective")
	}

	requireGuestShutdownBoundarySuccess(
		t,
		receipt.ValidateCompletion(ready, stopped, original),
	)

	requireGuestShutdownBoundarySuccess(
		t,
		guest.CompletionPublished(original),
	)

	if guest.State() != GuestCompleted {
		t.Fatalf("completion receipt ownership violated: %v", guest.State())
	}
}
