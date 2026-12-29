package guest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/networkprobe"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/miekg/dns"
)

func TestGuestNativeRecoveryHoldBinding(t *testing.T) {
	native := &networkprobe.HeldFlow{}

	flow := bindNativeGuestRecoveryHeldFlow(native)

	if !flow.valid() {
		t.Fatal("native held flow operations not bound")
	}

	if flow.counters() != native.Counters() {
		t.Fatal("native counters binding changed counter values")
	}

	release := make(chan struct{})
	close(release)

	expected := native.HoldForRecovery(t.Context(), release)

	if expected == nil {
		t.Fatal("invalid native lifecycle fixture")
	}

	if err := flow.holdForRecovery(
		t.Context(),
		release,
	); !errors.Is(err, expected) {
		t.Fatalf("native lifecycle error lost: %v", err)
	}

	expected = native.Close()

	if expected == nil {
		t.Fatal("invalid native close fixture")
	}

	if err := flow.closeFlow(); !errors.Is(err, expected) {
		t.Fatalf("native closure error lost: %v", err)
	}
}

func TestGuestNativeRecoveryHoldBindNil(t *testing.T) {
	flow := bindNativeGuestRecoveryHeldFlow(nil)

	if flow.counters != nil ||
		flow.holdForRecovery != nil ||
		flow.closeFlow != nil ||
		flow.valid() {
		t.Fatal("missing native flow exposed callable operations")
	}
}

func TestGuestNativeRecoveryHoldAcquisitionFailure(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	failure := errors.New("native acquisition failed")

	calls := 0

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			ctx context.Context,
			settings networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			calls++

			if ctx != t.Context() || settings != fixture.settings {
				t.Fatal("native acquisition binding changed")
			}

			return nil, failure
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, failure) ||
		calls != 1 {
		t.Fatalf(
			"native acquisition failure lost: hold=%v calls=%d err=%v",
			hold,
			calls,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldMissingAcquisition(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	calls := 0

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			calls++

			return nil, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		calls != 1 {
		t.Fatalf(
			"missing native acquisition accepted: hold=%v calls=%d err=%v",
			hold,
			calls,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldInvalidAcquiredFlow(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	native := &networkprobe.HeldFlow{}

	closeErr := native.Close()
	if closeErr == nil {
		t.Fatal("invalid native resource fixture")
	}

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			return native, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, errInvalidGuestRecoveryHoldCounters) ||
		!errors.Is(err, closeErr) {
		t.Fatalf(
			"invalid native resource accepted: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldPartialAcquisition(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)
	native := &networkprobe.HeldFlow{}

	failure := errors.New("partial native acquisition failed")
	closeErr := native.Close()

	if closeErr == nil {
		t.Fatal("invalid partial acquisition fixture")
	}

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			return native, failure
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, failure) ||
		!errors.Is(err, closeErr) ||
		errors.Is(err, errInvalidGuestRecoveryHoldCounters) {
		t.Fatalf(
			"partial native acquisition failure lost: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldCancelled(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	calls := 0

	hold, err := openNativeGuestRecoveryHoldWith(
		ctx,
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			calls++

			return nil, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) ||
		calls != 0 {
		t.Fatalf(
			"cancelled native acquisition executed: calls=%d err=%v",
			calls,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldNativeCancelled(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	hold, err := openNativeGuestRecoveryHold(
		ctx,
		fixture.settings,
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf(
			"native wrapper cancellation lost: hold=%v err=%v",
			hold,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldInvalidSettings(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	settings := fixture.settings
	settings.DNSRCode = 16

	calls := 0

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			calls++

			return nil, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		calls != 0 {
		t.Fatalf(
			"invalid native settings accepted: calls=%d err=%v",
			calls,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldInvalidDependencies(t *testing.T) {
	fixture := newGuestRecoveryHoldTestFixture(t)

	hold, err := openNativeGuestRecoveryHoldWith(
		t.Context(),
		fixture.settings,
		nil,
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("missing native acquisition accepted: %v", err)
	}

	var missing context.Context

	calls := 0

	hold, err = openNativeGuestRecoveryHoldWith(
		missing,
		fixture.settings,
		func(
			context.Context,
			networkprobe.ExternalProbeSettings,
		) (*networkprobe.HeldFlow, error) {
			calls++

			return nil, nil
		},
	)

	if hold != nil ||
		!errors.Is(err, errGuestRecoveryHold) ||
		calls != 0 {
		t.Fatalf(
			"missing native context accepted: calls=%d err=%v",
			calls,
			err,
		)
	}
}

func TestGuestNativeRecoveryHoldNativeInvalid(t *testing.T) {
	hold, err := openNativeGuestRecoveryHold(
		t.Context(),
		networkprobe.ExternalProbeSettings{},
	)

	if hold != nil || !errors.Is(err, errGuestRecoveryHold) {
		t.Fatalf("invalid native wrapper accepted: %v", err)
	}
}

// guestNativeRecoveryHoldSocketFixture owns independent loopback
// endpoints. Neither endpoint listens on an external interface.
type guestNativeRecoveryHoldSocketFixture struct {
	settings  networkprobe.ExternalProbeSettings
	tcp       *net.TCPListener
	dnsResult <-chan error
}

func serveGuestNativeRecoveryHoldDNS(
	udp *net.UDPConn,
) error {
	var buffer [512]byte

	size, peer, err := udp.ReadFromUDP(buffer[:])
	if err != nil {
		return err
	}

	if peer == nil || !peer.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		return errors.New("unexpected DNS fixture source")
	}

	var query dns.Msg

	if err := query.Unpack(buffer[:size]); err != nil {
		return err
	}

	if query.Response ||
		len(query.Question) != 1 ||
		query.Question[0].Name != "example.invalid." ||
		query.Question[0].Qtype != dns.TypeA ||
		query.Question[0].Qclass != dns.ClassINET {
		return errors.New("unexpected DNS fixture query")
	}

	var response dns.Msg

	response.SetReply(&query)
	response.Rcode = dns.RcodeNameError

	wire, err := response.Pack()
	if err != nil {
		return err
	}

	written, err := udp.WriteToUDP(wire, peer)
	if err != nil {
		return err
	}

	if written != len(wire) {
		return io.ErrShortWrite
	}

	return nil
}

func newGuestNativeRecoveryHoldSocketFixture(
	t *testing.T,
) guestNativeRecoveryHoldSocketFixture {
	t.Helper()

	loopback := net.IPv4(127, 0, 0, 1)

	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{IP: loopback},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})

	if err := listener.SetDeadline(
		time.Now().Add(5 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	udp, err := net.ListenUDP(
		"udp4",
		&net.UDPAddr{IP: loopback},
	)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	result := make(chan error, 1)

	t.Cleanup(func() {
		if err := udp.Close(); err != nil {
			t.Error(err)
		}

		waitGuestRecoveryHoldTestSignal(t, done)
	})

	if err := udp.SetDeadline(
		time.Now().Add(5 * time.Second),
	); err != nil {
		close(done)
		t.Fatal(err)
	}

	go func() {
		defer close(done)

		result <- serveGuestNativeRecoveryHoldDNS(udp)
	}()

	settings := newGuestRecoveryHoldTestFixture(t).settings

	settings.Source = netip.MustParseAddr("127.0.0.1")
	settings.TCPAllowed[0] = listener.Addr().(*net.TCPAddr).AddrPort()
	settings.UDPAllowed = udp.LocalAddr().(*net.UDPAddr).AddrPort()
	settings.DNSRCode = dns.RcodeNameError

	if !settings.Valid() {
		t.Fatal("invalid native loopback probe settings fixture")
	}

	return guestNativeRecoveryHoldSocketFixture{
		settings:  settings,
		tcp:       listener,
		dnsResult: result,
	}
}

func TestGuestNativeRecoveryHoldNativeLoopback(t *testing.T) {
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

	if err != nil || hold == nil {
		t.Fatalf("native loopback acquisition failed: %v", err)
	}

	t.Cleanup(func() {
		if err := hold.Close(t.Context()); err != nil {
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
		t.Fatal("native held TCP source identity changed")
	}

	if err := receiveGuestRecoveryHoldTestResult(
		t,
		fixture.dnsResult,
	); err != nil {
		t.Fatalf("native DNS fixture failed: %v", err)
	}

	select {
	case <-hold.Done():
		t.Fatal("native held flow completed before release")

	default:
	}

	if err := hold.Release(ctx); err != nil {
		t.Fatalf("native loopback release failed: %v", err)
	}

	waitGuestRecoveryHoldTestSignal(t, hold.Done())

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

	if err := hold.Close(ctx); err != nil {
		t.Fatalf("repeated native lifecycle closure failed: %v", err)
	}

	t.Log("Native loopback DNS exchange and TCP closure verified")
}

// Preserve the counter type relationship between the native
// network probe API and the recovery coordination contract.
var _ func(*networkprobe.HeldFlow) receipt.Counters = (*networkprobe.HeldFlow).Counters
