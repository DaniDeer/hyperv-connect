package observability

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Protocol identifies a supported forwarding protocol.
type Protocol uint8

const (
	ProtocolTCP Protocol = iota + 1
	ProtocolUDP
)

func (p Protocol) String() string {
	switch p {
	case ProtocolTCP:
		return "tcp"
	case ProtocolUDP:
		return "udp"
	default:
		return "unknown"
	}
}

// RejectionReason identifies a bounded admission outcome.
type RejectionReason uint8

const (
	RejectPolicy RejectionReason = iota + 1
	RejectCapacity
	RejectShutdown
	RejectMode
	RejectInvalidDestination
	RejectEndpoint
)

func (r RejectionReason) String() string {
	switch r {
	case RejectPolicy:
		return "policy"
	case RejectCapacity:
		return "capacity"
	case RejectShutdown:
		return "shutdown"
	case RejectMode:
		return "mode"
	case RejectInvalidDestination:
		return "invalid_destination"
	case RejectEndpoint:
		return "endpoint"
	default:
		return "unknown"
	}
}

// Outcome identifies a bounded flow termination outcome.
type Outcome uint8

const (
	OutcomeSuccess Outcome = iota + 1
	OutcomeCancelled
	OutcomeIdleTimeout
	OutcomeConnectError
	OutcomeRelayError
)

func (o Outcome) String() string {
	switch o {
	case OutcomeSuccess:
		return "success"
	case OutcomeCancelled:
		return "cancelled"
	case OutcomeIdleTimeout:
		return "idle_timeout"
	case OutcomeConnectError:
		return "connect_error"
	case OutcomeRelayError:
		return "relay_error"
	default:
		return "unknown"
	}
}

// Transfer contains protocol-independent flow statistics.
type Transfer struct {
	SentBytes         int64
	ReceivedBytes     int64
	SentDatagrams     int64
	ReceivedDatagrams int64
}

// FlowMetrics provides typed, concurrency-safe forwarding
// instrumentation with bounded metric attribute values.
type FlowMetrics struct {
	requests        metric.Int64Counter
	rejections      metric.Int64Counter
	active          metric.Int64UpDownCounter
	completed       metric.Int64Counter
	duration        metric.Float64Histogram
	bytes           metric.Int64Counter
	datagrams       metric.Int64Counter
	connectDuration metric.Float64Histogram
}

// NewFlowMetrics registers the forwarding instruments.
func NewFlowMetrics(o *Observability) (*FlowMetrics, error) {
	if o == nil {
		return nil, fmt.Errorf("observability required")
	}

	meter := o.Meter()
	f := &FlowMetrics{}

	var err error

	f.requests, err = meter.Int64Counter(
		"hyperv_connect.flow.requests",
	)
	if err != nil {
		return nil, err
	}

	f.rejections, err = meter.Int64Counter(
		"hyperv_connect.flow.rejections",
	)
	if err != nil {
		return nil, err
	}

	f.active, err = meter.Int64UpDownCounter(
		"hyperv_connect.flow.active",
	)
	if err != nil {
		return nil, err
	}

	f.completed, err = meter.Int64Counter(
		"hyperv_connect.flow.completed",
	)
	if err != nil {
		return nil, err
	}

	f.duration, err = meter.Float64Histogram(
		"hyperv_connect.flow.duration",
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}

	f.bytes, err = meter.Int64Counter(
		"hyperv_connect.flow.bytes",
		metric.WithUnit("By"),
	)
	if err != nil {
		return nil, err
	}

	f.datagrams, err = meter.Int64Counter(
		"hyperv_connect.flow.datagrams",
	)
	if err != nil {
		return nil, err
	}

	f.connectDuration, err = meter.Float64Histogram(
		"hyperv_connect.transport.connect.duration",
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}

	return f, nil
}

func protocolAttribute(p Protocol) attribute.KeyValue {
	return attribute.String("protocol", p.String())
}

// Requested records an incoming forwarding request.
func (f *FlowMetrics) Requested(
	ctx context.Context,
	p Protocol,
) {
	f.requests.Add(ctx, 1, metric.WithAttributes(
		protocolAttribute(p),
	))
}

// Rejected records a rejected forwarding request.
func (f *FlowMetrics) Rejected(
	ctx context.Context,
	p Protocol,
	reason RejectionReason,
) {
	f.rejections.Add(ctx, 1, metric.WithAttributes(
		protocolAttribute(p),
		attribute.String("reason", reason.String()),
	))
}

// Admitted records a successfully admitted flow.
func (f *FlowMetrics) Admitted(
	ctx context.Context,
	p Protocol,
) {
	f.active.Add(ctx, 1, metric.WithAttributes(
		protocolAttribute(p),
	))
}

// Finished records completion of a previously admitted flow.
//
// Each Admitted call must have exactly one matching
// Finished call, including failure and cancellation paths.
func (f *FlowMetrics) Finished(
	ctx context.Context,
	p Protocol,
	outcome Outcome,
	duration time.Duration,
	transfer Transfer,
) {
	protocol := protocolAttribute(p)

	f.active.Add(ctx, -1, metric.WithAttributes(
		protocol,
	))

	f.completed.Add(ctx, 1, metric.WithAttributes(
		protocol,
		attribute.String("outcome", outcome.String()),
	))

	if duration >= 0 {
		f.duration.Record(ctx, duration.Seconds(),
			metric.WithAttributes(protocol))
	}

	f.recordTransfer(ctx, protocol, "outbound",
		transfer.SentBytes, transfer.SentDatagrams,
		p == ProtocolUDP)

	f.recordTransfer(ctx, protocol, "inbound",
		transfer.ReceivedBytes, transfer.ReceivedDatagrams,
		p == ProtocolUDP)
}

func (f *FlowMetrics) recordTransfer(
	ctx context.Context,
	protocol attribute.KeyValue,
	direction string,
	bytes, datagrams int64,
	recordDatagrams bool,
) {
	attrs := metric.WithAttributes(
		protocol,
		attribute.String("direction", direction),
	)

	if bytes > 0 {
		f.bytes.Add(ctx, bytes, attrs)
	}

	if recordDatagrams && datagrams > 0 {
		f.datagrams.Add(ctx, datagrams, attrs)
	}
}

// Connected records native transport connection latency,
// including failed connection attempts.
func (f *FlowMetrics) Connected(
	ctx context.Context,
	p Protocol,
	outcome Outcome,
	duration time.Duration,
) {
	if duration < 0 {
		return
	}

	f.connectDuration.Record(
		ctx,
		duration.Seconds(),
		metric.WithAttributes(
			protocolAttribute(p),
			attribute.String("outcome", outcome.String()),
		),
	)
}
