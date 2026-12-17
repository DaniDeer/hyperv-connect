package observability

import (
	"io"
	"log/slog"

	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

const instrumentationScope = "hyperv-connect"

// Providers contains the telemetry dependencies supplied
// by the application composition root.
//
// Nil providers are replaced by no-op implementations.
type Providers struct {
	Metrics metric.MeterProvider
	Traces  trace.TracerProvider
	Logger  *slog.Logger
}

// Observability provides scoped access to telemetry.
//
// It does not own provider lifecycle, exporters, network
// listeners or background workers.
type Observability struct {
	meter  metric.Meter
	tracer trace.Tracer
	logger *slog.Logger
}

// New creates an observability instance using explicitly
// supplied providers without modifying global state.
func New(providers Providers) *Observability {
	if providers.Metrics == nil {
		providers.Metrics = metricnoop.NewMeterProvider()
	}

	if providers.Traces == nil {
		providers.Traces = tracenoop.NewTracerProvider()
	}

	if providers.Logger == nil {
		providers.Logger = slog.New(
			slog.NewTextHandler(io.Discard, nil),
		)
	}

	return &Observability{
		meter: providers.Metrics.Meter(
			instrumentationScope,
		),
		tracer: providers.Traces.Tracer(
			instrumentationScope,
		),
		logger: providers.Logger,
	}
}

// Meter returns the scoped OpenTelemetry meter.
func (o *Observability) Meter() metric.Meter {
	return o.meter
}

// Tracer returns the scoped OpenTelemetry tracer.
func (o *Observability) Tracer() trace.Tracer {
	return o.tracer
}

// Logger returns the injected structured logger.
func (o *Observability) Logger() *slog.Logger {
	return o.logger
}
