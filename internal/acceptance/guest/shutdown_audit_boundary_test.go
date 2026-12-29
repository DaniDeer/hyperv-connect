package guest

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func TestGuestShutdownAuditBoundaryCancelledReceiptReader(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{})
	cancelled := make(chan struct{})
	releaseReader := make(chan struct{})

	release := sync.OnceFunc(func() {
		close(releaseReader)
	})
	defer release()

	hold := &guestShutdownHold{
		flow: &guestShutdownHeldFlow{
			counters: func() receipt.Counters {
				return receipt.Counters{}
			},
			observe: func(context.Context) error {
				return nil
			},
			close: func() error {
				return nil
			},
		},
		done: make(chan struct{}),
	}

	expected := errors.New("receipt reader cancellation failure")

	completed := make(chan guestShutdownReadResult, 1)

	go func(execution context.Context) {
		value, err := receiveGuestShutdownStopped(
			execution,
			hold,
			func(inputContext context.Context) (receipt.Receipt, error) {
				close(started)

				<-inputContext.Done()
				close(cancelled)

				<-releaseReader

				return receipt.Receipt{}, errors.Join(
					inputContext.Err(),
					expected,
				)
			},
		)

		completed <- guestShutdownReadResult{
			value: value,
			err:   err,
		}
	}(ctx)

	waitGuestRecoveryHoldTestSignal(t, started)

	cancel()

	waitGuestRecoveryHoldTestSignal(t, cancelled)

	select {
	case <-completed:
		t.Fatal("shutdown returned before receipt reader completed")

	default:
	}

	release()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case result := <-completed:
		if result.value != (receipt.Receipt{}) ||
			!errors.Is(result.err, context.Canceled) ||
			!errors.Is(result.err, expected) {
			t.Fatalf(
				"receipt cancellation result: %+v %v",
				result.value, result.err,
			)
		}

	case <-timer.C:
		t.Fatal("cancelled receipt reader was not joined")
	}
}

func TestGuestShutdownAuditBoundaryCancelledBeforeObservation(
	t *testing.T,
) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	accesses := 0

	hold := &guestShutdownHold{
		flow: &guestShutdownHeldFlow{
			counters: func() receipt.Counters {
				accesses++

				return receipt.Counters{}
			},
			observe: func(context.Context) error {
				accesses++

				return nil
			},
			close: func() error {
				accesses++

				return nil
			},
		},
		cancel: cancel,
		done:   make(chan struct{}),
	}

	hold.run(ctx)

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	if accesses != 0 ||
		hold.result != (receipt.Counters{}) ||
		!errors.Is(hold.observationErr, context.Canceled) {
		t.Fatalf(
			"cancelled observation accessed flow: accesses=%d err=%v",
			accesses, hold.observationErr,
		)
	}
}

func TestGuestShutdownAuditBoundaryNativeHeldFlow(
	t *testing.T,
) {
	fixture := newGuestNativeRecoveryHoldSocketFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	flow, err := networkprobe.OpenHeldFlow(
		ctx,
		fixture.settings,
	)
	if err != nil || flow == nil {
		t.Fatalf("native shutdown flow acquisition failed: %v", err)
	}

	t.Cleanup(func() {
		if err := flow.Close(); err != nil {
			t.Error(err)
		}
	})

	peer, err := fixture.tcp.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := peer.Close(); err != nil {
			t.Error(err)
		}
	})

	if peer.RemoteAddr().(*net.TCPAddr).AddrPort().Addr() !=
		fixture.settings.Source {
		t.Fatal("native shutdown flow source identity changed")
	}

	if err := receiveGuestRecoveryHoldTestResult(
		t,
		fixture.dnsResult,
	); err != nil {
		t.Fatalf("native DNS fixture failed: %v", err)
	}

	bound := bindNativeGuestShutdownHeldFlow(flow)
	if !bound.valid() {
		t.Fatal("native shutdown flow binding invalid")
	}

	initial := bound.counters()

	if initial != flow.Counters() ||
		initial.SentDatagrams != 1 ||
		initial.ReceivedDatagrams != 1 ||
		initial.SentBytes <= 0 ||
		initial.ReceivedBytes <= 0 {
		t.Fatalf("incorrect native shutdown counters: %+v", initial)
	}

	observation, stopObservation := context.WithCancel(ctx)
	stopObservation()

	if err := bound.observe(observation); !errors.Is(
		err, context.Canceled,
	) {
		t.Fatalf("native observation cancellation lost: %v", err)
	}

	if bound.counters() != initial {
		t.Fatal("cancelled observation modified completed counters")
	}

	if err := bound.close(); err != nil {
		t.Fatalf("native shutdown socket closure failed: %v", err)
	}

	if err := peer.SetReadDeadline(
		time.Now().Add(2 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	var buffer [1]byte

	size, err := peer.Read(buffer[:])

	if size != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf(
			"native TCP closure not observed: size=%d err=%v",
			size, err,
		)
	}

	if err := bound.close(); err != nil {
		t.Fatalf("repeated native shutdown closure failed: %v", err)
	}

	if bound.counters() != initial {
		t.Fatal("socket cleanup modified completed counters")
	}

	t.Log("Native shutdown binding, DNS counters and TCP closure verified")
}
