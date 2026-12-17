package observability

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func newTestLocal(t *testing.T) *Local {
	t.Helper()

	local := NewLocal(nil)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		_ = local.Shutdown(ctx)
	})

	return local
}

func collectTestMetrics(
	t *testing.T,
	local *Local,
) metricdata.ResourceMetrics {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	snapshot, err := local.Collect(ctx)
	if err != nil {
		t.Fatalf("collect metrics: %v", err)
	}

	return snapshot
}

func findTestCounter(
	t *testing.T,
	snapshot metricdata.ResourceMetrics,
	name string,
) metricdata.Sum[int64] {
	t.Helper()

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != name {
				continue
			}

			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("unexpected aggregation: %T",
					instrument.Data)
			}

			return sum
		}
	}

	t.Fatalf("metric %q not found", name)

	return metricdata.Sum[int64]{}
}

func sumTestCounter(sum metricdata.Sum[int64]) int64 {
	var total int64

	for _, point := range sum.DataPoints {
		total += point.Value
	}

	return total
}

func TestLocalMetricAggregation(t *testing.T) {
	local := newTestLocal(t)
	ctx := context.Background()

	counter, err := local.Telemetry().Meter().Int64Counter(
		"test.flows",
	)
	if err != nil {
		t.Fatal(err)
	}

	counter.Add(ctx, 2)
	counter.Add(ctx, 3)

	first := collectTestMetrics(t, local)
	sum := findTestCounter(t, first, "test.flows")

	if got := sumTestCounter(sum); got != 5 {
		t.Fatalf("expected 5 events, got %d", got)
	}

	if sum.Temporality != metricdata.CumulativeTemporality {
		t.Fatal("expected cumulative temporality")
	}

	if !sum.IsMonotonic {
		t.Fatal("expected monotonic counter")
	}

	counter.Add(ctx, 7)

	second := collectTestMetrics(t, local)

	if got := sumTestCounter(
		findTestCounter(t, second, "test.flows"),
	); got != 12 {
		t.Fatalf("expected cumulative total 12, got %d", got)
	}
}

func TestLocalConcurrentMetricRecording(t *testing.T) {
	local := newTestLocal(t)
	ctx := context.Background()

	counter, err := local.Telemetry().Meter().Int64Counter(
		"test.concurrent",
	)
	if err != nil {
		t.Fatal(err)
	}

	var workers sync.WaitGroup

	for range 20 {
		workers.Add(1)

		go func() {
			defer workers.Done()

			for range 100 {
				counter.Add(ctx, 1)
			}
		}()
	}

	workers.Wait()

	snapshot := collectTestMetrics(t, local)

	if got := sumTestCounter(
		findTestCounter(t, snapshot, "test.concurrent"),
	); got != 2000 {
		t.Fatalf("expected 2000 events, got %d", got)
	}
}

func TestLocalResourceIdentity(t *testing.T) {
	local := newTestLocal(t)

	snapshot := collectTestMetrics(t, local)

	value, ok := snapshot.Resource.Set().Value(
		attribute.Key("service.name"),
	)

	if !ok || value.AsString() != "hyperv-connect" {
		t.Fatal("unexpected telemetry resource identity")
	}
}

func TestLocalMetricCardinalityLimit(t *testing.T) {
	local := newTestLocal(t)
	ctx := context.Background()

	counter, err := local.Telemetry().Meter().Int64Counter(
		"test.cardinality",
	)
	if err != nil {
		t.Fatal(err)
	}

	events := metricCardinalityLimit * 4

	for i := range events {
		counter.Add(
			ctx,
			1,
			metric.WithAttributes(
				attribute.Int("test.dimension", i),
			),
		)
	}

	snapshot := collectTestMetrics(t, local)
	sum := findTestCounter(t, snapshot, "test.cardinality")

	if len(sum.DataPoints) > metricCardinalityLimit {
		t.Fatalf("cardinality limit exceeded: %d",
			len(sum.DataPoints))
	}

	var overflowFound bool

	for _, point := range sum.DataPoints {
		value, ok := point.Attributes.Value(
			attribute.Key("otel.metric.overflow"),
		)

		if ok && value.AsBool() {
			overflowFound = true
		}
	}

	if !overflowFound {
		t.Fatal("expected overflow aggregation")
	}

	if got := sumTestCounter(sum); got != int64(events) {
		t.Fatalf("metric events lost: expected %d, got %d",
			events, got)
	}
}

func TestLocalTracingDisabled(t *testing.T) {
	local := newTestLocal(t)

	_, span := local.Telemetry().Tracer().Start(
		context.Background(),
		"test.operation",
	)
	defer span.End()

	if span.IsRecording() {
		t.Fatal("local provider unexpectedly records traces")
	}
}

func TestLocalProviderShutdown(t *testing.T) {
	local := NewLocal(nil)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if err := local.Shutdown(ctx); err != nil {
		t.Fatalf("provider shutdown failed: %v", err)
	}

	if _, err := local.Collect(ctx); err == nil {
		t.Fatal("collection unexpectedly succeeded after shutdown")
	}
}
