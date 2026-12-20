package gateway

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/metric"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

func TestRuntimeShutdownCollectionFailure(t *testing.T) {
	for _, tc := range []struct {
		name           string
		metrics        config.MetricsConfig
		cleanupFailure bool
	}{
		{
			name: "InternalCollection",
		},
		{
			name: "LocalSnapshot",
			metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				OnShutdown: true,
			},
		},
		{
			name:           "InternalCollectionAndCleanupFailure",
			cleanupFailure: true,
		},
		{
			name: "LocalSnapshotAndCleanupFailure",
			metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				OnShutdown: true,
			},
			cleanupFailure: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testRuntimeCollectionFailure(
				t,
				tc.metrics,
				tc.cleanupFailure,
			)
		})
	}
}

func testRuntimeCollectionFailure(
	t *testing.T,
	metrics config.MetricsConfig,
	cleanupFailure bool,
) {
	t.Helper()

	sink := &runtimePeriodicSink{}

	r := newPeriodicRuntimeTest(t, metrics, sink)
	provider := r.telemetry

	r.logger = provider.Telemetry().Logger()

	meter := provider.Telemetry().Meter()

	gauge, err := meter.Int64ObservableGauge(
		"test.shutdown.collection",
	)
	if err != nil {
		t.Fatal(err)
	}

	collectionErr := errors.New("injected final collection failure")
	cleanupErr := errors.New("injected registration cleanup failure")

	var callbackCalls int

	registration, err := meter.RegisterCallback(
		func(_ context.Context, observer metric.Observer) error {
			callbackCalls++

			observer.ObserveInt64(gauge, 1)

			return collectionErr
		},
		gauge,
	)
	if err != nil {
		t.Fatal(err)
	}

	tracked := &trackedMetricRegistration{
		Registration: registration,
	}

	if cleanupFailure {
		tracked.err = cleanupErr
	}

	r.auditRegistrations = append(
		r.auditRegistrations,
		tracked,
	)

	shutdownErr := r.Shutdown(nil)

	if cleanupFailure {
		if !errors.Is(shutdownErr, ErrRuntimeTelemetryShutdown) {
			t.Fatalf("cleanup failure misclassified: %v", shutdownErr)
		}

		if !errors.Is(shutdownErr, cleanupErr) {
			t.Fatal("cleanup failure cause was lost")
		}
	} else if shutdownErr != nil {
		t.Fatalf("collection failure prevented cleanup: %v", shutdownErr)
	}

	if callbackCalls != 1 {
		t.Errorf("unexpected collection count: %d", callbackCalls)
	}

	if tracked.calls != 1 {
		t.Errorf("unexpected deregistration count: %d", tracked.calls)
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

	logs := string(sink.snapshot())

	if !strings.Contains(
		logs,
		`"msg":"metrics.collection.failed"`,
	) {
		t.Error("missing final collection failure evidence")
	}

	if !strings.Contains(logs, `"trigger":"shutdown"`) {
		t.Error("missing shutdown collection trigger")
	}

	if strings.Contains(logs, collectionErr.Error()) {
		t.Error("raw collection failure leaked into structured evidence")
	}

	stopped := strings.Contains(
		logs,
		`"msg":"runtime.stopped"`,
	)

	failed := strings.Contains(
		logs,
		`"msg":"runtime.telemetry.shutdown.failed"`,
	)

	if stopped == cleanupFailure || failed != cleanupFailure {
		t.Error("incorrect runtime shutdown lifecycle evidence")
	}
}
