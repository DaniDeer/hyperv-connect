package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func TestRuntimeFinalSnapshotConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		metrics config.MetricsConfig
		emit    bool
	}{
		{
			name: "default disabled",
		},
		{
			name: "explicit disabled",
			metrics: config.MetricsConfig{
				Output: config.MetricOutputNone,
			},
		},
		{
			name: "periodic only",
			metrics: config.MetricsConfig{
				Output:   config.MetricOutputLocal,
				Interval: "5s",
			},
		},
		{
			name: "shutdown only",
			metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				OnShutdown: true,
			},
			emit: true,
		},
		{
			name: "periodic and shutdown",
			metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				Interval:   "5s",
				OnShutdown: true,
			},
			emit: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sink := &runtimePeriodicSink{}

			r := newPeriodicRuntimeTest(
				t,
				tc.metrics,
				sink,
			)

			provider := r.telemetry

			var collections atomic.Uint64

			counter, err := provider.Telemetry().
				Meter().
				Int64ObservableCounter(
					"test.final.collection",
				)
			if err != nil {
				t.Fatal(err)
			}

			registration, err := provider.Telemetry().
				Meter().
				RegisterCallback(
					func(
						_ context.Context,
						observer metric.Observer,
					) error {
						collections.Add(1)
						observer.ObserveInt64(counter, 1)
						return nil
					},
					counter,
				)
			if err != nil {
				t.Fatal(err)
			}

			r.auditRegistrations = append(
				r.auditRegistrations,
				registration,
			)

			// Complete a flow before runtime shutdown.
			ctx := r.lifecycle.Context()

			r.flowObserver.Requested(
				ctx,
				observability.ProtocolTCP,
			)

			_, flow := r.flowObserver.StartFlow(
				ctx,
				observability.ProtocolTCP,
			)

			flow.Connected(
				observability.OutcomeSuccess,
				time.Millisecond,
			)

			flow.Finish(
				observability.OutcomeSuccess,
				observability.Transfer{
					SentBytes:     1024,
					ReceivedBytes: 2048,
				},
			)

			// Exercise the real runtime shutdown sequence.
			if err := r.Shutdown(nil); err != nil {
				t.Fatal(err)
			}

			if collections.Load() != 1 {
				t.Fatalf(
					"expected one final collection, got %d",
					collections.Load(),
				)
			}

			raw := bytes.TrimSpace(sink.snapshot())

			if !tc.emit {
				if len(raw) != 0 {
					t.Fatal("disabled final output emitted a snapshot")
				}
			} else {
				assertFinalRuntimeSnapshot(t, raw)
			}

			if r.telemetry != nil ||
				r.flowObserver != nil ||
				r.tcpAudit != nil ||
				r.udpAudit != nil ||
				len(r.auditRegistrations) != 0 {
				t.Fatal("telemetry resources remained after shutdown")
			}

			if _, err := provider.Collect(
				context.Background(),
			); err == nil {
				t.Fatal("provider remained usable after shutdown")
			}

			// Repeated telemetry cleanup must be harmless.
			before := sink.snapshot()

			if err := r.shutdownObservability(); err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(before, sink.snapshot()) {
				t.Fatal("repeated shutdown emitted additional output")
			}

			if collections.Load() != 1 {
				t.Fatal("repeated shutdown performed another collection")
			}
		})
	}
}

func TestRuntimeFinalSnapshotFailureStillCleansUp(t *testing.T) {
	sink := &runtimePeriodicSink{}

	r := newPeriodicRuntimeTest(
		t,
		config.MetricsConfig{
			Output:     config.MetricOutputLocal,
			OnShutdown: true,
		},
		sink,
	)

	provider := r.telemetry

	counter, err := provider.Telemetry().
		Meter().
		Int64Counter("hyperv_connect.flow.requests")
	if err != nil {
		t.Fatal(err)
	}

	const marker = "SENSITIVE_FINAL_SNAPSHOT_TEST"

	counter.Add(
		context.Background(),
		1,
		metric.WithAttributes(
			attribute.String("protocol", marker),
		),
	)

	// A diagnostic error must not prevent telemetry cleanup.
	r.lifecycle.Stop()
	r.workers.Wait()

	err = r.shutdownObservability()

	if err != nil {
		t.Fatalf("snapshot failure prevented cleanup: %v", err)
	}

	raw := bytes.TrimSpace(sink.snapshot())

	if bytes.Contains(raw, []byte(marker)) {
		t.Fatal("shutdown diagnostics disclosed sensitive input")
	}

	var record struct {
		Level     string `json:"level"`
		Message   string `json:"msg"`
		Component string `json:"component"`
		Trigger   string `json:"trigger"`
	}

	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatalf("expected one structured failure event: %v", err)
	}

	if record.Level != "ERROR" ||
		record.Message != "metrics.collection.failed" ||
		record.Component != "observability" ||
		record.Trigger != "shutdown" {
		t.Fatalf("unexpected collection failure evidence: %+v", record)
	}

	if r.telemetry != nil ||
		r.flowObserver != nil ||
		r.tcpAudit != nil ||
		r.udpAudit != nil ||
		len(r.auditRegistrations) != 0 {
		t.Fatal("snapshot failure prevented resource cleanup")
	}

	if _, err := provider.Collect(
		context.Background(),
	); err == nil {
		t.Fatal("provider remained usable after cleanup")
	}

	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}
}
