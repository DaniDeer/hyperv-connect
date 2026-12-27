package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

var (
	errExternalCapacityLifecycleTestFailure = errors.New("external capacity lifecycle failed")
	errExternalCapacityLifecycleTestCleanup = errors.New("external capacity lifecycle cleanup failed")
)

var externalCapacityTestStages = []string{
	"initial_idle",
	"acquire_tcp",
	"acquire_udp",
	"initial_udp_exchange",
	"observe_tcp",
	"observe_udp",
	"verify_udp",
	"verify_tcp",
	"snapshot_hold",
	"close_tcp",
	"close_udp",
	"readmit_tcp",
	"readmission_idle",
	"readmit_udp",
	"final_idle",
}

type externalCapacityLifecycleTestConn struct {
	net.Conn

	name    string
	fixture *externalCapacityLifecycleFixture
	closed  int
}

func (c *externalCapacityLifecycleTestConn) Close() error {
	c.closed++

	err := c.fixture.step("close_" + c.name)

	if c.fixture.cleanupFailure == c.name {
		return errors.Join(err, errExternalCapacityLifecycleTestCleanup)
	}

	return err
}

type externalCapacityLifecycleFixture struct {
	t              *testing.T
	source         netip.Addr
	tcpTargets     [2]netip.AddrPort
	udpTarget      netip.AddrPort
	tcp            *externalCapacityLifecycleTestConn
	udp            *externalCapacityLifecycleTestConn
	calls          []string
	waits          int
	exchanges      int
	failAt         string
	cleanupFailure string
}

func newExternalCapacityLifecycleFixture(
	t *testing.T,
) *externalCapacityLifecycleFixture {
	t.Helper()

	f := &externalCapacityLifecycleFixture{
		t:      t,
		source: netip.MustParseAddr("192.0.2.2"),
		tcpTargets: [2]netip.AddrPort{
			netip.MustParseAddrPort("192.0.2.10:9001"),
			netip.MustParseAddrPort("192.0.2.10:9002"),
		},
		udpTarget: netip.MustParseAddrPort("192.0.2.10:53"),
	}

	f.tcp = &externalCapacityLifecycleTestConn{
		name: "tcp", fixture: f,
	}
	f.udp = &externalCapacityLifecycleTestConn{
		name: "udp", fixture: f,
	}

	return f
}

func (f *externalCapacityLifecycleFixture) step(name string) error {
	f.calls = append(f.calls, name)

	if f.failAt == name {
		return errExternalCapacityLifecycleTestFailure
	}

	return nil
}

func (f *externalCapacityLifecycleFixture) checkEndpoint(
	source netip.Addr,
	target netip.AddrPort,
	expected netip.AddrPort,
) {
	if source != f.source || target != expected {
		f.t.Error("unexpected external capacity endpoint")
	}
}

func (f *externalCapacityLifecycleFixture) requireActive() {
	if f.tcp.closed != 0 || f.udp.closed != 0 {
		f.t.Error("capacity flow released prematurely")
	}
}

func (f *externalCapacityLifecycleFixture) requireReleased() {
	if f.tcp.closed != 1 || f.udp.closed != 1 {
		f.t.Error("capacity flows not released before readmission")
	}
}

func (f *externalCapacityLifecycleFixture) wait(
	_ context.Context,
	duration time.Duration,
) error {
	f.waits++

	switch f.waits {
	case 1:
		if duration != 65*time.Second {
			f.t.Errorf("initial idle duration = %v", duration)
		}

		return f.step("initial_idle")

	case 2:
		f.requireActive()

		if duration != 12*time.Second {
			f.t.Errorf("snapshot hold duration = %v", duration)
		}

		return f.step("snapshot_hold")

	case 3:
		f.requireReleased()

		if duration != 65*time.Second {
			f.t.Errorf("readmission idle duration = %v", duration)
		}

		return f.step("readmission_idle")

	case 4:
		f.requireReleased()

		if duration != 65*time.Second {
			f.t.Errorf("final idle duration = %v", duration)
		}

		return f.step("final_idle")

	default:
		f.t.Error("unexpected capacity wait")
		return errExternalCapacityLifecycleTestFailure
	}
}

func (f *externalCapacityLifecycleFixture) operations() externalCapacityOperations {
	return externalCapacityOperations{
		acquireTCP: func(
			_ context.Context, source netip.Addr, target netip.AddrPort,
		) (net.Conn, error) {
			f.checkEndpoint(source, target, f.tcpTargets[0])

			if err := f.step("acquire_tcp"); err != nil {
				return nil, err
			}

			return f.tcp, nil
		},

		acquireUDP: func(
			_ context.Context, source netip.Addr, target netip.AddrPort,
		) (net.Conn, error) {
			f.checkEndpoint(source, target, f.udpTarget)

			if err := f.step("acquire_udp"); err != nil {
				return nil, err
			}

			return f.udp, nil
		},

		exchangeUDP: func(
			_ context.Context,
			conn net.Conn,
			name string,
			rcode uint8,
			address netip.Addr,
		) error {
			f.requireActive()
			f.exchanges++

			if conn != f.udp ||
				name != "example.invalid" ||
				rcode != 3 ||
				address.IsValid() {
				f.t.Error("unexpected external capacity DNS exchange")
			}

			if f.exchanges == 1 {
				return f.step("initial_udp_exchange")
			}

			return f.step("verify_udp")
		},

		observeTCP: func(
			_ context.Context, source netip.Addr, target netip.AddrPort,
		) error {
			f.requireActive()
			f.checkEndpoint(source, target, f.tcpTargets[1])

			return f.step("observe_tcp")
		},

		observeUDP: func(
			_ context.Context,
			source netip.Addr,
			target netip.AddrPort,
			rcode uint8,
		) error {
			f.requireActive()
			f.checkEndpoint(source, target, f.udpTarget)

			if rcode != 3 {
				f.t.Error("unexpected observation response code")
			}

			return f.step("observe_udp")
		},

		verifyTCP: func(_ context.Context, conn net.Conn) error {
			f.requireActive()

			if conn != f.tcp {
				f.t.Error("unexpected TCP verification socket")
			}

			return f.step("verify_tcp")
		},

		wait: f.wait,

		readmitTCP: func(
			_ context.Context, source netip.Addr, target netip.AddrPort,
		) error {
			f.requireReleased()
			f.checkEndpoint(source, target, f.tcpTargets[1])

			return f.step("readmit_tcp")
		},

		readmitUDP: func(
			_ context.Context,
			source netip.Addr,
			target netip.AddrPort,
			rcode uint8,
		) error {
			f.requireReleased()
			f.checkEndpoint(source, target, f.udpTarget)

			if rcode != 3 {
				f.t.Error("unexpected readmission response code")
			}

			return f.step("readmit_udp")
		},
	}
}

func (f *externalCapacityLifecycleFixture) run(ctx context.Context) error {
	return runExternalCapacityWith(
		ctx, f.source, f.tcpTargets, f.udpTarget, 3, f.operations(),
	)
}

func TestExternalCapacityLifecycleTimingContract(t *testing.T) {
	if externalCapacitySnapshotGrace != 12*time.Second ||
		udpIdleTimeout+udpIdleGrace != 65*time.Second {
		t.Fatal("external capacity timing contract changed")
	}
}

func TestExternalCapacityLifecycleValid(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	if err := f.run(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(f.calls, externalCapacityTestStages) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 ||
		f.waits != 4 ||
		f.exchanges != 2 {
		t.Fatalf("external capacity sequence = %v", f.calls)
	}
}

func TestExternalCapacityLifecycleFailures(t *testing.T) {
	for index, stage := range externalCapacityTestStages {
		t.Run(stage, func(t *testing.T) {
			f := newExternalCapacityLifecycleFixture(t)
			f.failAt = stage

			err := f.run(t.Context())

			if !errors.Is(err, errExternalCapacityLifecycleTestFailure) {
				t.Fatalf("failure at %s: %v", stage, err)
			}

			if len(f.calls) < index+1 ||
				!slices.Equal(
					f.calls[:index+1],
					externalCapacityTestStages[:index+1],
				) {
				t.Fatalf("invalid failure sequence at %s: %v", stage, f.calls)
			}

			for _, call := range f.calls[index+1:] {
				if call != "close_tcp" && call != "close_udp" {
					t.Fatalf("operation executed after failure: %s", call)
				}
			}

			wantTCP := 0
			wantUDP := 0

			if index > 1 {
				wantTCP = 1
			}

			if index > 2 {
				wantUDP = 1
			}

			if f.tcp.closed != wantTCP || f.udp.closed != wantUDP {
				t.Fatalf("invalid cleanup at %s: TCP=%d UDP=%d",
					stage, f.tcp.closed, f.udp.closed)
			}
		})
	}
}

func TestExternalCapacityLifecycleCleanupFailure(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	f.failAt = "observe_udp"
	f.cleanupFailure = "tcp"

	err := f.run(t.Context())

	if !errors.Is(err, errExternalCapacityLifecycleTestFailure) ||
		!errors.Is(err, errExternalCapacityLifecycleTestCleanup) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 {
		t.Fatalf("combined capacity failure = %v", err)
	}
}

func TestExternalCapacityLifecycleCancelledBeforeStart(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.run(ctx)

	if !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
		t.Fatalf("cancelled capacity lifecycle = %v", err)
	}
}

func TestExternalCapacityLifecycleCancellationDuringHold(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	operations := f.operations()
	wait := operations.wait

	operations.wait = func(ctx context.Context, duration time.Duration) error {
		err := wait(ctx, duration)

		if duration == externalCapacitySnapshotGrace {
			cancel()
		}

		return err
	}

	err := runExternalCapacityWith(
		ctx, f.source, f.tcpTargets, f.udpTarget, 3, operations,
	)

	if !errors.Is(err, context.Canceled) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 1 ||
		slices.Contains(f.calls, "readmit_tcp") {
		t.Fatalf("cancelled capacity hold: %v, error = %v", f.calls, err)
	}
}

func TestExternalCapacityLifecycleInvalidDNSCode(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	err := runExternalCapacityWith(
		t.Context(),
		f.source,
		f.tcpTargets,
		f.udpTarget,
		16,
		f.operations(),
	)

	if !errors.Is(err, errInvalidDNSProbe) || len(f.calls) != 0 {
		t.Fatalf("invalid capacity DNS response code: %v", err)
	}
}

func TestExternalCapacityLifecycleInvalidDependencies(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	operations := f.operations()
	operations.readmitUDP = nil

	err := runExternalCapacityWith(
		t.Context(), f.source, f.tcpTargets, f.udpTarget, 3, operations,
	)

	if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
		t.Fatalf("invalid lifecycle dependencies: %v", err)
	}
}

func TestExternalCapacityLifecycleDuplicateTargets(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)

	f.tcpTargets[1] = f.tcpTargets[0]

	err := f.run(t.Context())

	if !errors.Is(err, errInvalidProbeSocket) || len(f.calls) != 0 {
		t.Fatalf("duplicate TCP capacity targets: %v", err)
	}
}
