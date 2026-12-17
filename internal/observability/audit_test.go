package observability

import (
	"context"
	"log/slog"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/audit"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

const auditMetricName = "hyperv_connect.audit.suppressed"

func newAuditTestLogger(t *testing.T) *audit.Logger {
	t.Helper()

	logger, err := audit.NewStructured(
		0.001,
		2,
		testutil.NewEnabledDiscardLogger(),
	)
	if err != nil {
		t.Fatal(err)
	}

	return logger
}

func collectAuditMetrics(
	t *testing.T,
	local *Local,
) map[string]int64 {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	snapshot, err := local.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}

	values := make(map[string]int64)

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != auditMetricName {
				continue
			}

			if instrument.Unit != "{event}" {
				t.Fatal("incorrect audit metric unit")
			}

			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatal("unexpected audit metric aggregation")
			}

			if !sum.IsMonotonic {
				t.Fatal("audit counter is not monotonic")
			}

			if sum.Temporality != metricdata.CumulativeTemporality {
				t.Fatal("audit counter is not cumulative")
			}

			for _, point := range sum.DataPoints {
				if point.Attributes.Len() != 1 {
					t.Fatal("unexpected metric attributes")
				}

				protocol, ok := point.Attributes.Value(
					attribute.Key("protocol"),
				)

				if !ok {
					t.Fatal("missing protocol attribute")
				}

				key := protocol.AsString()

				if _, exists := values[key]; exists {
					t.Fatalf("duplicate metric series: %s", key)
				}

				values[key] = point.Value
			}
		}
	}

	return values
}

func assertAuditMetrics(
	t *testing.T,
	local *Local,
	want map[string]int64,
) {
	t.Helper()

	got := collectAuditMetrics(t, local)

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected metrics %v, got %v", want, got)
	}
}

func TestAuditMetricsProtocolIsolation(t *testing.T) {
	local := newTestLocal(t)

	tcpLogger := newAuditTestLogger(t)
	udpLogger := newAuditTestLogger(t)

	tcpRegistration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		tcpLogger.SuppressedTotal,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := tcpRegistration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	udpRegistration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolUDP,
		udpLogger.SuppressedTotal,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := udpRegistration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	assertAuditMetrics(t, local, map[string]int64{
		"tcp": 0,
		"udp": 0,
	})

	ctx := context.Background()

	for range 10 {
		tcpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.closed")
	}

	for range 20 {
		udpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.rejected")
	}

	expected := map[string]int64{
		"tcp": 8,
		"udp": 18,
	}

	assertAuditMetrics(t, local, expected)

	// Repeated collection must not increment the counters.
	for range 5 {
		assertAuditMetrics(t, local, expected)
	}

	for range 10 {
		udpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.rejected")
	}

	assertAuditMetrics(t, local, map[string]int64{
		"tcp": 8,
		"udp": 28,
	})

	if tcpLogger.SuppressedTotal() != 8 {
		t.Fatal("TCP source counter unexpectedly modified")
	}

	if udpLogger.SuppressedTotal() != 28 {
		t.Fatal("UDP source counter unexpectedly modified")
	}
}

func TestAuditMetricsCallbackLifecycle(t *testing.T) {
	local := newTestLocal(t)

	var calls int

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolUDP,
		func() uint64 {
			calls++
			return 42
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	assertAuditMetrics(t, local, map[string]int64{
		"udp": 42,
	})

	if calls == 0 {
		t.Fatal("metric callback was not invoked")
	}

	if err := registration.Unregister(); err != nil {
		t.Fatal(err)
	}

	previousCalls := calls

	for range 5 {
		collectAuditMetrics(t, local)
	}

	if calls != previousCalls {
		t.Fatal("callback invoked after unregistration")
	}

	// Explicit unregistration must be idempotent.
	if err := registration.Unregister(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditMetricsOverflowProtection(t *testing.T) {
	local := newTestLocal(t)

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		func() uint64 {
			return math.MaxUint64
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	assertAuditMetrics(t, local, map[string]int64{
		"tcp": math.MaxInt64,
	})
}

func TestAuditMetricsInvalidConfiguration(t *testing.T) {
	local := newTestLocal(t)

	source := func() uint64 {
		return 0
	}

	tests := []struct {
		name      string
		telemetry *Observability
		protocol  Protocol
		source    func() uint64
	}{
		{
			"nil telemetry",
			nil,
			ProtocolTCP,
			source,
		},
		{
			"nil source",
			local.Telemetry(),
			ProtocolTCP,
			nil,
		},
		{
			"unknown protocol",
			local.Telemetry(),
			Protocol(0),
			source,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registration, err := RegisterAuditMetrics(
				tc.telemetry,
				tc.protocol,
				tc.source,
			)

			if err == nil {
				if registration != nil {
					_ = registration.Unregister()
				}

				t.Fatal("invalid configuration accepted")
			}
		})
	}
}
