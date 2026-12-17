package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

type testMeterProvider struct {
	metric.MeterProvider

	scope string
	calls int
}

func (p *testMeterProvider) Meter(
	name string,
	opts ...metric.MeterOption,
) metric.Meter {
	p.scope = name
	p.calls++

	return p.MeterProvider.Meter(name, opts...)
}

type testTracerProvider struct {
	trace.TracerProvider

	scope string
	calls int
}

func (p *testTracerProvider) Tracer(
	name string,
	opts ...trace.TracerOption,
) trace.Tracer {
	p.scope = name
	p.calls++

	return p.TracerProvider.Tracer(name, opts...)
}

func TestObservabilityNoopDefaults(t *testing.T) {
	o := New(Providers{})

	if o.Meter() == nil {
		t.Fatal("missing default meter")
	}

	if o.Tracer() == nil {
		t.Fatal("missing default tracer")
	}

	if o.Logger() == nil {
		t.Fatal("missing default logger")
	}

	ctx := context.Background()

	for _, level := range []slog.Level{
		slog.LevelDebug,
		slog.LevelInfo,
		slog.LevelWarn,
		slog.LevelError,
	} {
		if o.Logger().Enabled(ctx, level) {
			t.Fatalf("default logger enabled for level %v", level)
		}
	}

	counter, err := o.Meter().Int64Counter("test.events")
	if err != nil {
		t.Fatal(err)
	}

	counter.Add(ctx, 1)

	_, span := o.Tracer().Start(ctx, "test.operation")

	if span.IsRecording() {
		t.Fatal("default tracer unexpectedly records spans")
	}

	span.End()

	o.Logger().Info("test event")
}

func TestObservabilityProviderInjection(t *testing.T) {
	mp := &testMeterProvider{
		MeterProvider: metricnoop.NewMeterProvider(),
	}

	tp := &testTracerProvider{
		TracerProvider: tracenoop.NewTracerProvider(),
	}

	var output bytes.Buffer

	logger := slog.New(
		slog.NewJSONHandler(&output, nil),
	)

	o := New(Providers{
		Metrics: mp,
		Traces:  tp,
		Logger:  logger,
	})

	if mp.calls != 1 || mp.scope != instrumentationScope {
		t.Fatalf("unexpected meter initialization: %+v", mp)
	}

	if tp.calls != 1 || tp.scope != instrumentationScope {
		t.Fatalf("unexpected tracer initialization: %+v", tp)
	}

	if o.Logger() != logger {
		t.Fatal("injected logger was replaced")
	}

	o.Logger().Info(
		"flow admitted",
		"protocol", "udp",
		"active_flows", 1,
	)

	var event map[string]any

	if err := json.Unmarshal(output.Bytes(), &event); err != nil {
		t.Fatalf("decode structured log: %v", err)
	}

	if event["msg"] != "flow admitted" ||
		event["protocol"] != "udp" ||
		event["active_flows"] != float64(1) {
		t.Fatalf("unexpected structured event: %v", event)
	}
}

func TestObservabilityInstanceIsolation(t *testing.T) {
	var firstOutput bytes.Buffer
	var secondOutput bytes.Buffer

	first := New(Providers{
		Logger: slog.New(
			slog.NewJSONHandler(&firstOutput, nil),
		),
	})

	second := New(Providers{
		Logger: slog.New(
			slog.NewJSONHandler(&secondOutput, nil),
		),
	})

	first.Logger().Info("first instance")

	if firstOutput.Len() == 0 {
		t.Fatal("first instance did not emit log")
	}

	if secondOutput.Len() != 0 {
		t.Fatal("log leaked into second instance")
	}

	second.Logger().Info("second instance")

	if secondOutput.Len() == 0 {
		t.Fatal("second instance did not emit log")
	}

	if bytes.Contains(
		firstOutput.Bytes(),
		[]byte("second instance"),
	) {
		t.Fatal("log leaked into first instance")
	}
}
