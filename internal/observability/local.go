package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
)

const metricCardinalityLimit = 128

// Local owns the local telemetry provider and its reader.
//
// Metrics are collected on demand. No exporters, network
// listeners or periodic collection workers are configured.
type Local struct {
	telemetry *Observability
	provider  *sdkmetric.MeterProvider
	reader    *sdkmetric.ManualReader
}

// NewLocal creates local observability with metrics enabled
// and tracing disabled.
func NewLocal(logger *slog.Logger) *Local {
	reader := sdkmetric.NewManualReader()

	res := resource.NewSchemaless(
		attribute.String("service.name", "hyperv-connect"),
	)

	provider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(reader),
		sdkmetric.WithCardinalityLimit(metricCardinalityLimit),
	)

	return &Local{
		telemetry: New(Providers{
			Metrics: provider,
			Logger:  logger,
		}),
		provider: provider,
		reader:   reader,
	}
}

// Telemetry returns the instrumentation dependencies.
func (l *Local) Telemetry() *Observability {
	return l.telemetry
}

// Collect returns a snapshot of the aggregated local metrics.
func (l *Local) Collect(
	ctx context.Context,
) (metricdata.ResourceMetrics, error) {
	var snapshot metricdata.ResourceMetrics

	err := l.reader.Collect(ctx, &snapshot)

	return snapshot, err
}

// Shutdown releases the SDK provider's resources.
//
// The application composition root owns shutdown ordering.
func (l *Local) Shutdown(ctx context.Context) error {
	return l.provider.Shutdown(ctx)
}
