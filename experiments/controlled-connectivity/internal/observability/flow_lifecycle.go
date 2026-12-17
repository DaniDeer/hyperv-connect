package observability

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// FlowObserver combines typed forwarding metrics and tracing.
//
// It does not own telemetry providers, network connections,
// admission slots or application lifecycle.
type FlowObserver struct {
	metrics *FlowMetrics
	tracer  trace.Tracer
}

// NewFlowObserver creates forwarding instrumentation.
func NewFlowObserver(
	o *Observability,
) (*FlowObserver, error) {
	if o == nil {
		return nil, fmt.Errorf("observability required")
	}

	metrics, err := NewFlowMetrics(o)
	if err != nil {
		return nil, err
	}

	return &FlowObserver{
		metrics: metrics,
		tracer:  o.Tracer(),
	}, nil
}

// Requested records an incoming forwarding request.
func (o *FlowObserver) Requested(
	ctx context.Context,
	protocol Protocol,
) {
	o.metrics.Requested(ctx, protocol)
}

// Rejected records a forwarding rejection.
func (o *FlowObserver) Rejected(
	ctx context.Context,
	protocol Protocol,
	reason RejectionReason,
) {
	o.metrics.Rejected(ctx, protocol, reason)
}

// Flow represents the telemetry lifecycle of an admitted flow.
//
// Each started flow must be finished. Repeated Finish calls
// are safe and do not duplicate completion metrics.
type Flow struct {
	metrics  *FlowMetrics
	protocol Protocol
	ctx      context.Context
	span     trace.Span
	started  time.Time

	mu       sync.Mutex
	finished bool
	once     sync.Once
}

// StartFlow begins instrumentation for an admitted flow.
//
// The returned context carries the flow's trace span and
// preserves parent cancellation and deadlines.
func (o *FlowObserver) StartFlow(
	ctx context.Context,
	protocol Protocol,
) (context.Context, *Flow) {
	ctx, span := o.tracer.Start(
		ctx,
		"network.flow",
		trace.WithAttributes(
			protocolAttribute(protocol),
		),
	)

	flow := &Flow{
		metrics:  o.metrics,
		protocol: protocol,
		ctx:      ctx,
		span:     span,
		started:  time.Now(),
	}

	o.metrics.Admitted(ctx, protocol)

	return ctx, flow
}

// Connected records a native transport connection attempt.
func (f *Flow) Connected(
	outcome Outcome,
	duration time.Duration,
) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.finished || duration < 0 {
		return
	}

	f.metrics.Connected(
		f.ctx,
		f.protocol,
		outcome,
		duration,
	)

	f.span.AddEvent(
		"transport.connect",
		trace.WithAttributes(
			attribute.String(
				"outcome", outcome.String(),
			),
			attribute.Float64(
				"duration_seconds", duration.Seconds(),
			),
		),
	)
}

// Finish records the final outcome and closes the trace span.
//
// Cancellation and idle expiration are expected lifecycle
// outcomes rather than trace errors.
func (f *Flow) Finish(
	outcome Outcome,
	transfer Transfer,
) {
	f.once.Do(func() {
		f.mu.Lock()
		defer f.mu.Unlock()

		f.finished = true

		f.metrics.Finished(
			f.ctx,
			f.protocol,
			outcome,
			time.Since(f.started),
			transfer,
		)

		f.span.SetAttributes(
			attribute.String(
				"outcome", outcome.String(),
			),
			attribute.Int64(
				"sent_bytes", transfer.SentBytes,
			),
			attribute.Int64(
				"received_bytes", transfer.ReceivedBytes,
			),
		)

		if f.protocol == ProtocolUDP {
			f.span.SetAttributes(
				attribute.Int64(
					"sent_datagrams",
					transfer.SentDatagrams,
				),
				attribute.Int64(
					"received_datagrams",
					transfer.ReceivedDatagrams,
				),
			)
		}

		switch outcome {
		case OutcomeSuccess:
			f.span.SetStatus(codes.Ok, "")

		case OutcomeConnectError, OutcomeRelayError:
			f.span.SetStatus(
				codes.Error,
				outcome.String(),
			)
		}

		f.span.End()
	})
}
