package observability

import (
	"context"
	"fmt"
	"math"

	"go.opentelemetry.io/otel/metric"
)

// RegisterAuditMetrics observes the cumulative number of
// rate-limited audit events for a single protocol.
//
// The source must be concurrency-safe, non-blocking and
// monotonically increasing for the registration lifetime.
//
// The returned registration belongs to the caller.
func RegisterAuditMetrics(
	o *Observability,
	protocol Protocol,
	suppressedTotal func() uint64,
) (metric.Registration, error) {
	if o == nil || suppressedTotal == nil {
		return nil, fmt.Errorf("invalid audit metric configuration")
	}

	if protocol != ProtocolTCP && protocol != ProtocolUDP {
		return nil, fmt.Errorf("invalid audit metric protocol")
	}

	meter := o.Meter()

	counter, err := meter.Int64ObservableCounter(
		"hyperv_connect.audit.suppressed",
		metric.WithDescription(
			"Cumulative audit events suppressed by rate limiting",
		),
		metric.WithUnit("{event}"),
	)
	if err != nil {
		return nil, fmt.Errorf(
			"create audit suppression counter: %w",
			err,
		)
	}

	attrs := metric.WithAttributes(
		protocolAttribute(protocol),
	)

	registration, err := meter.RegisterCallback(
		func(_ context.Context, observer metric.Observer) error {
			total := suppressedTotal()

			// Preserve monotonicity when converting uint64
			// accounting to the SDK's signed counter type.
			if total > math.MaxInt64 {
				total = math.MaxInt64
			}

			observer.ObserveInt64(
				counter,
				int64(total),
				attrs,
			)

			return nil
		},
		counter,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"register audit metric callback: %w",
			err,
		)
	}

	return registration, nil
}
