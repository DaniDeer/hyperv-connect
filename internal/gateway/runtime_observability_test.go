package gateway

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"go.opentelemetry.io/otel/metric"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

func TestRuntimeObservabilityAuditMetrics(t *testing.T) {
	r := newTestRuntimeObservability(t)

	if r.flowObserver == nil ||
		r.tcpAudit == nil ||
		r.udpAudit == nil {
		t.Fatal("missing runtime observability dependencies")
	}

	if r.tcpAudit == r.udpAudit {
		t.Fatal("protocol audit loggers must be independent")
	}

	if len(r.auditRegistrations) != 2 {
		t.Fatal("expected two audit registrations")
	}

	ctx := context.Background()

	initial := collectRuntimeAuditSuppression(t, r)

	if initial["tcp"] != 0 || initial["udp"] != 0 {
		t.Fatalf("unexpected initial audit counters: %v", initial)
	}

	// Exhaust the TCP audit budget without consuming UDP tokens.
	for i := 0; i < 1000; i++ {
		r.tcpAudit.LogAttrs(
			ctx,
			slog.LevelInfo,
			"test.audit",
		)
	}

	tcpTotal := r.tcpAudit.SuppressedTotal()

	if tcpTotal == 0 {
		t.Fatal("TCP audit suppression was not exercised")
	}

	if r.udpAudit.SuppressedTotal() != 0 {
		t.Fatal("TCP activity affected UDP audit budget")
	}

	first := collectRuntimeAuditSuppression(t, r)

	if first["tcp"] != testutil.CheckedInt64(t, tcpTotal) ||
		first["udp"] != 0 {
		t.Fatalf("unexpected TCP-only snapshot: %v", first)
	}

	// Exhaust the independent UDP audit budget.
	for i := 0; i < 500; i++ {
		r.udpAudit.LogAttrs(
			ctx,
			slog.LevelInfo,
			"test.audit",
		)
	}

	udpTotal := r.udpAudit.SuppressedTotal()

	if udpTotal == 0 {
		t.Fatal("UDP audit suppression was not exercised")
	}

	if r.tcpAudit.SuppressedTotal() != tcpTotal {
		t.Fatal("UDP activity affected TCP audit counter")
	}

	second := collectRuntimeAuditSuppression(t, r)

	if second["tcp"] != testutil.CheckedInt64(t, tcpTotal) ||
		second["udp"] != testutil.CheckedInt64(t, udpTotal) {
		t.Fatalf("unexpected combined snapshot: %v", second)
	}

	// Collection must not reset or duplicate cumulative counters.
	repeated := collectRuntimeAuditSuppression(t, r)

	if repeated["tcp"] != second["tcp"] ||
		repeated["udp"] != second["udp"] {
		t.Fatalf("unstable cumulative snapshot: %v", repeated)
	}
}

func TestRuntimeObservabilityShutdown(t *testing.T) {
	r := newTestRuntimeObservability(t)

	provider := r.telemetry

	var callbackCalls int

	registration, err := observability.RegisterAuditMetrics(
		provider.Telemetry(),
		observability.ProtocolTCP,
		func() uint64 {
			callbackCalls++
			return 0
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	r.auditRegistrations = append(
		r.auditRegistrations,
		registration,
	)

	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}

	if callbackCalls != 1 {
		t.Fatalf(
			"expected one final collection callback, got %d",
			callbackCalls,
		)
	}

	if r.telemetry != nil ||
		r.flowObserver != nil ||
		r.tcpAudit != nil ||
		r.udpAudit != nil ||
		len(r.auditRegistrations) != 0 {
		t.Fatal("runtime retained telemetry ownership")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if _, err := provider.Collect(ctx); err == nil {
		t.Fatal("provider remained available after shutdown")
	}

	if err := r.shutdownObservability(); err != nil {
		t.Fatalf("repeated shutdown failed: %v", err)
	}

	if callbackCalls != 1 {
		t.Fatal("repeated shutdown invoked audit callback")
	}
}

func TestRuntimeObservabilityEmptyShutdown(t *testing.T) {
	r := &Runtime{}

	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeObservabilityExplicitDeregistration(t *testing.T) {
	r := newTestRuntimeObservability(t)

	injectedErr := errors.New("injected deregistration error")

	tcp := &trackedMetricRegistration{
		Registration: r.auditRegistrations[0],
	}

	udp := &trackedMetricRegistration{
		Registration: r.auditRegistrations[1],
		err:          injectedErr,
	}

	r.auditRegistrations[0] = tcp
	r.auditRegistrations[1] = udp

	provider := r.telemetry

	err := r.shutdownObservability()

	if !errors.Is(err, injectedErr) {
		t.Fatalf("missing deregistration error: %v", err)
	}

	// The UDP error must not prevent TCP deregistration.
	if tcp.calls != 1 || udp.calls != 1 {
		t.Fatalf(
			"incorrect deregistration calls: tcp=%d udp=%d",
			tcp.calls,
			udp.calls,
		)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if _, err := provider.Collect(ctx); err == nil {
		t.Fatal("provider shutdown skipped after deregistration error")
	}

	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}

	if tcp.calls != 1 || udp.calls != 1 {
		t.Fatal("repeated cleanup deregistered callbacks again")
	}
}

func TestRuntimeObservabilityPartialInitialization(t *testing.T) {
	logger := testutil.NewEnabledDiscardLogger()

	r := &Runtime{
		telemetry: observability.NewLocal(logger),
		lifecycle: lifecycle.New(context.Background()),
	}

	t.Cleanup(func() {
		if err := r.shutdownObservability(); err != nil {
			t.Error(err)
		}
	})

	provider := r.telemetry

	var callbackCalls int

	registration, err := observability.RegisterAuditMetrics(
		provider.Telemetry(),
		observability.ProtocolTCP,
		func() uint64 {
			callbackCalls++
			return 0
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	tracked := &trackedMetricRegistration{
		Registration: registration,
	}

	// Simulate failure after registering the first callback.
	r.auditRegistrations = []metric.Registration{
		tracked,
	}

	if err := r.Shutdown(nil); err != nil {
		t.Fatal(err)
	}

	if callbackCalls != 1 {
		t.Fatalf("incorrect final collection count: %d",
			callbackCalls)
	}

	if tracked.calls != 1 {
		t.Fatal("partial initialization registration not released")
	}

	if r.telemetry != nil || len(r.auditRegistrations) != 0 {
		t.Fatal("partial runtime retained telemetry ownership")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if _, err := provider.Collect(ctx); err == nil {
		t.Fatal("partially initialized provider was not shut down")
	}
}

func TestRuntimeObservabilityPreservedOnShutdownFailure(t *testing.T) {
	r := newTestRuntimeObservability(t)

	r.lifecycle = lifecycle.New(context.Background())

	provider := r.telemetry
	observer := r.flowObserver

	tcp := &trackedMetricRegistration{
		Registration: r.auditRegistrations[0],
	}

	udp := &trackedMetricRegistration{
		Registration: r.auditRegistrations[1],
	}

	r.auditRegistrations[0] = tcp
	r.auditRegistrations[1] = udp

	// Simulate a service cleanup that consumes the network
	// shutdown budget but terminates when cancelled.
	r.closers = append(
		r.closers,
		func(ctx context.Context) {
			<-ctx.Done()
		},
	)

	err := r.shutdown(nil, 25*time.Millisecond)

	if errors.Is(err, ErrRuntimeTelemetryShutdown) {
		t.Fatal("incomplete network shutdown misclassified")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected network shutdown result: %v", err)
	}

	if r.telemetry != provider ||
		r.flowObserver != observer {
		t.Fatal("telemetry released after failed network shutdown")
	}

	if r.tcpAudit == nil || r.udpAudit == nil {
		t.Fatal("audit loggers released prematurely")
	}

	if len(r.auditRegistrations) != 2 {
		t.Fatal("audit registrations released prematurely")
	}

	if tcp.calls != 0 || udp.calls != 0 {
		t.Fatal("audit callbacks deregistered prematurely")
	}

	// Both callbacks and the actual SDK must remain available.
	values := collectRuntimeAuditSuppression(t, r)

	if values["tcp"] != 0 || values["udp"] != 0 {
		t.Fatalf("unexpected retained audit counters: %v", values)
	}
}

func TestRuntimeShutdownPropagatesTelemetryFailure(t *testing.T) {
	r := newTestRuntimeObservability(t)

	r.lifecycle = lifecycle.New(t.Context())

	injectedErr := errors.New("injected telemetry cleanup failure")

	provider := r.telemetry

	registration := &trackedMetricRegistration{
		Registration: r.auditRegistrations[0],
		err:          injectedErr,
	}

	r.auditRegistrations[0] = registration

	err := r.Shutdown(nil)

	if !errors.Is(err, ErrRuntimeTelemetryShutdown) {
		t.Fatal("telemetry shutdown failure not classified")
	}

	if !errors.Is(err, injectedErr) {
		t.Fatal("underlying telemetry failure not preserved")
	}

	if registration.calls != 1 {
		t.Error("telemetry registration cleanup not attempted")
	}

	if r.lifecycle.Active() != 0 {
		t.Error("remaining active runtime handlers")
	}

	if r.telemetry != nil ||
		r.flowObserver != nil ||
		r.tcpAudit != nil ||
		r.udpAudit != nil ||
		len(r.auditRegistrations) != 0 {
		t.Error("runtime retained telemetry ownership")
	}

	if _, err := provider.Collect(t.Context()); err == nil {
		t.Error("telemetry provider remained available after shutdown")
	}
}
