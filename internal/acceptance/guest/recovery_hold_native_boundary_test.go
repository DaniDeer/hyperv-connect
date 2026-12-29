package guest

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
)

func TestGuestNativeRecoveryHoldCancelledAfterAcquisition(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	native := &networkprobe.HeldFlow{}

	closeErr := native.Close()
	if closeErr == nil {
		t.Fatal("invalid acquired resource fixture")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold, err := openNativeGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			cancel()

			return native, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, closeErr) ||
		errors.Is(err, errInvalidGuestRecoveryHoldCounters) {
		t.Fatalf(
			"cancelled native acquisition lost: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldCombinedAcquisitionCancellation(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	native := &networkprobe.HeldFlow{}

	failure := errors.New("native acquisition completion failed")
	closeErr := native.Close()

	if closeErr == nil {
		t.Fatal("invalid native acquisition fixture")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hold, err := openNativeGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			cancel()

			return native, failure
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, closeErr) {
		t.Fatalf(
			"combined native acquisition failure lost: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldNativeExpiredDeadline(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	hold, err := openNativeGuestRecoveryHold(
		ctx,
		fixture.settings,
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"expired native acquisition accepted: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldNativeMissingContext(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	var missing context.Context

	hold, err := openNativeGuestRecoveryHold(
		missing,
		fixture.settings,
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf(
			"missing native context accepted: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func acceptGuestNativeRecoveryHoldPeer(
	t *testing.T,
	fixture guestNativeRecoveryHoldSocketFixture,
) *net.TCPConn {
	t.Helper()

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
		t.Fatal("native source identity changed")
	}

	if err := receiveGuestRecoveryHoldTestResult(
		t,
		fixture.dnsResult,
	); err != nil {
		t.Fatalf("native DNS fixture failed: %v", err)
	}

	return peer
}

func verifyGuestNativeRecoveryHoldPeerClosed(
	t *testing.T,
	peer *net.TCPConn,
) {
	t.Helper()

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
			size,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldNativeLoopbackCancellation(t *testing.T) {
	fixture := newGuestNativeRecoveryHoldSocketFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	hold, err := openNativeGuestRecoveryHold(
		ctx,
		fixture.settings,
	)

	if hold == nil || err != nil {
		t.Fatalf("native loopback acquisition failed: %v", err)
	}

	t.Cleanup(func() {
		err := hold.Close(t.Context())

		if err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})

	peer := acceptGuestNativeRecoveryHoldPeer(t, fixture)

	cancel()

	err = hold.Close(ctx)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("native cancellation cleanup failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	verifyGuestNativeRecoveryHoldPeerClosed(t, peer)

	t.Log("Native loopback cancellation and TCP cleanup verified")
}

func TestGuestNativeRecoveryHoldNativeLoopbackPartialAcquisition(t *testing.T) {
	fixture := newGuestNativeRecoveryHoldSocketFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	failure := errors.New("native acquisition completion failed")

	hold, err := openNativeGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			execution context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			flow, err := networkprobe.OpenHeldFlow(
				execution,
				settings,
			)
			if err != nil {
				return flow, err
			}

			return flow, failure
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, failure) {
		t.Fatalf(
			"partial native acquisition accepted: hold=%v err=%v",
			hold,
			err,
		)
	}

	peer := acceptGuestNativeRecoveryHoldPeer(t, fixture)

	verifyGuestNativeRecoveryHoldPeerClosed(t, peer)

	t.Log("Native partially acquired TCP resource cleanup verified")
}

func TestGuestNativeRecoveryHoldNativeLoopbackDNSFailure(t *testing.T) {
	fixture := newGuestNativeRecoveryHoldSocketFixture(t)

	// The server still returns NXDOMAIN. The configured
	// expected response code deliberately does not match.
	fixture.settings.DNSRCode = 0

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	hold, err := openNativeGuestRecoveryHold(
		ctx,
		fixture.settings,
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, errInvalidGuestRecoveryHoldCounters) {
		t.Fatalf(
			"unexpected DNS acquisition result: hold=%v err=%v",
			hold,
			err,
		)
	}

	peer := acceptGuestNativeRecoveryHoldPeer(t, fixture)

	verifyGuestNativeRecoveryHoldPeerClosed(t, peer)

	t.Log("Native invalid DNS response and acquired TCP cleanup verified")
}

func TestGuestNativeRecoveryHoldNativeLoopbackCompletedCancellation(t *testing.T) {
	fixture := newGuestNativeRecoveryHoldSocketFixture(t)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		5*time.Second,
	)
	defer cancel()

	hold, err := openNativeGuestRecoveryHold(
		ctx,
		fixture.settings,
	)

	if hold == nil || err != nil {
		t.Fatalf("native loopback acquisition failed: %v", err)
	}

	t.Cleanup(func() {
		if err := hold.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})

	peer := acceptGuestNativeRecoveryHoldPeer(t, fixture)

	if err := hold.Release(ctx); err != nil {
		t.Fatalf("native release failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

	verifyGuestNativeRecoveryHoldPeerClosed(t, peer)

	cancel()

	err = hold.Release(ctx)

	if !errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("completed release cancellation lost: %v", err)
	}

	if err := hold.Close(ctx); err != nil {
		t.Fatalf("completed worker cleanup changed result: %v", err)
	}
}
