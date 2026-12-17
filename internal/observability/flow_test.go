package observability

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func newTestFlowMetrics(
	t *testing.T,
) (*Local, *FlowMetrics) {
	t.Helper()

	local := newTestLocal(t)

	metrics, err := NewFlowMetrics(local.Telemetry())
	if err != nil {
		t.Fatal(err)
	}

	return local, metrics
}

func flowMetricValue(
	sum metricdata.Sum[int64],
	attrs ...attribute.KeyValue,
) int64 {
	expected := attribute.NewSet(attrs...)

	for _, point := range sum.DataPoints {
		if point.Attributes.Equals(&expected) {
			return point.Value
		}
	}

	return 0
}

func TestFlowMetricsLifecycle(t *testing.T) {
	local, metrics := newTestFlowMetrics(t)
	ctx := context.Background()

	tcp := attribute.String("protocol", "tcp")
	udp := attribute.String("protocol", "udp")

	metrics.Requested(ctx, ProtocolUDP)
	metrics.Rejected(ctx, ProtocolUDP, RejectPolicy)

	metrics.Requested(ctx, ProtocolUDP)
	metrics.Admitted(ctx, ProtocolUDP)

	metrics.Requested(ctx, ProtocolTCP)
	metrics.Admitted(ctx, ProtocolTCP)

	snapshot := collectTestMetrics(t, local)

	requests := findTestCounter(
		t, snapshot, "hyperv_connect.flow.requests",
	)

	if flowMetricValue(requests, udp) != 2 ||
		flowMetricValue(requests, tcp) != 1 {
		t.Fatal("incorrect protocol request accounting")
	}

	rejections := findTestCounter(
		t, snapshot, "hyperv_connect.flow.rejections",
	)

	if flowMetricValue(
		rejections,
		udp,
		attribute.String("reason", "policy"),
	) != 1 {
		t.Fatal("incorrect rejection accounting")
	}

	active := findTestCounter(
		t, snapshot, "hyperv_connect.flow.active",
	)

	if flowMetricValue(active, udp) != 1 ||
		flowMetricValue(active, tcp) != 1 {
		t.Fatal("incorrect active flow accounting")
	}

	metrics.Finished(
		ctx,
		ProtocolUDP,
		OutcomeIdleTimeout,
		time.Second,
		Transfer{},
	)

	metrics.Finished(
		ctx,
		ProtocolTCP,
		OutcomeSuccess,
		time.Second,
		Transfer{},
	)

	snapshot = collectTestMetrics(t, local)

	active = findTestCounter(
		t, snapshot, "hyperv_connect.flow.active",
	)

	if sumTestCounter(active) != 0 {
		t.Fatal("active flows remained after completion")
	}

	completed := findTestCounter(
		t, snapshot, "hyperv_connect.flow.completed",
	)

	if flowMetricValue(
		completed,
		udp,
		attribute.String("outcome", "idle_timeout"),
	) != 1 {
		t.Fatal("incorrect UDP completion accounting")
	}

	if flowMetricValue(
		completed,
		tcp,
		attribute.String("outcome", "success"),
	) != 1 {
		t.Fatal("incorrect TCP completion accounting")
	}
}

func TestFlowMetricsTransferStatistics(t *testing.T) {
	local, metrics := newTestFlowMetrics(t)
	ctx := context.Background()

	metrics.Admitted(ctx, ProtocolUDP)

	metrics.Finished(
		ctx,
		ProtocolUDP,
		OutcomeSuccess,
		time.Second,
		Transfer{
			SentBytes:         1200,
			ReceivedBytes:     0,
			SentDatagrams:     2,
			ReceivedDatagrams: 1,
		},
	)

	metrics.Admitted(ctx, ProtocolTCP)

	metrics.Finished(
		ctx,
		ProtocolTCP,
		OutcomeSuccess,
		time.Second,
		Transfer{
			SentBytes:         3000,
			ReceivedBytes:     4000,
			SentDatagrams:     99,
			ReceivedDatagrams: 99,
		},
	)

	snapshot := collectTestMetrics(t, local)

	bytes := findTestCounter(
		t, snapshot, "hyperv_connect.flow.bytes",
	)

	datagrams := findTestCounter(
		t, snapshot, "hyperv_connect.flow.datagrams",
	)

	udp := attribute.String("protocol", "udp")
	tcp := attribute.String("protocol", "tcp")

	outbound := attribute.String("direction", "outbound")
	inbound := attribute.String("direction", "inbound")

	if flowMetricValue(bytes, udp, outbound) != 1200 ||
		flowMetricValue(bytes, tcp, outbound) != 3000 ||
		flowMetricValue(bytes, tcp, inbound) != 4000 {
		t.Fatal("incorrect directional byte accounting")
	}

	if flowMetricValue(datagrams, udp, outbound) != 2 ||
		flowMetricValue(datagrams, udp, inbound) != 1 {
		t.Fatal("incorrect UDP datagram accounting")
	}

	if sumTestCounter(datagrams) != 3 {
		t.Fatal("unexpected TCP datagram metrics")
	}
}

func TestFlowMetricsHistograms(t *testing.T) {
	local, metrics := newTestFlowMetrics(t)
	ctx := context.Background()

	metrics.Admitted(ctx, ProtocolUDP)

	metrics.Connected(
		ctx, ProtocolUDP, OutcomeSuccess,
		250*time.Millisecond,
	)

	metrics.Connected(
		ctx, ProtocolUDP, OutcomeConnectError,
		500*time.Millisecond,
	)

	metrics.Finished(
		ctx, ProtocolUDP, OutcomeSuccess,
		2*time.Second, Transfer{},
	)

	snapshot := collectTestMetrics(t, local)

	var flowCount, connectCount uint64
	var flowSum, connectSum float64

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			histogram, ok := instrument.Data.(metricdata.Histogram[float64])
			if !ok {
				continue
			}

			for _, point := range histogram.DataPoints {
				switch instrument.Name {
				case "hyperv_connect.flow.duration":
					flowCount += point.Count
					flowSum += point.Sum

				case "hyperv_connect.transport.connect.duration":
					connectCount += point.Count
					connectSum += point.Sum
				}
			}
		}
	}

	if flowCount != 1 || flowSum != 2 {
		t.Fatal("incorrect flow duration histogram")
	}

	if connectCount != 2 || connectSum != 0.75 {
		t.Fatal("incorrect connection duration histogram")
	}
}

func TestFlowMetricsBoundedAttributes(t *testing.T) {
	local, metrics := newTestFlowMetrics(t)
	ctx := context.Background()

	for i := 100; i < 200; i++ {
		metrics.Rejected(
			ctx,
			Protocol(i),
			RejectionReason(i),
		)
	}

	snapshot := collectTestMetrics(t, local)

	rejections := findTestCounter(
		t, snapshot, "hyperv_connect.flow.rejections",
	)

	if len(rejections.DataPoints) != 1 {
		t.Fatal("invalid enums created unbounded attributes")
	}

	if flowMetricValue(
		rejections,
		attribute.String("protocol", "unknown"),
		attribute.String("reason", "unknown"),
	) != 100 {
		t.Fatal("unexpected unknown attribute aggregation")
	}
}

func TestFlowMetricsConcurrentAccounting(t *testing.T) {
	local, metrics := newTestFlowMetrics(t)
	ctx := context.Background()

	var workers sync.WaitGroup

	for range 20 {
		workers.Add(1)

		go func() {
			defer workers.Done()

			for range 100 {
				metrics.Requested(ctx, ProtocolUDP)
				metrics.Admitted(ctx, ProtocolUDP)

				metrics.Finished(
					ctx,
					ProtocolUDP,
					OutcomeSuccess,
					time.Millisecond,
					Transfer{
						SentBytes:     100,
						SentDatagrams: 1,
					},
				)
			}
		}()
	}

	workers.Wait()

	snapshot := collectTestMetrics(t, local)

	expected := map[string]int64{
		"hyperv_connect.flow.requests":  2000,
		"hyperv_connect.flow.active":    0,
		"hyperv_connect.flow.completed": 2000,
		"hyperv_connect.flow.bytes":     200000,
		"hyperv_connect.flow.datagrams": 2000,
	}

	for name, want := range expected {
		got := sumTestCounter(
			findTestCounter(t, snapshot, name),
		)

		if got != want {
			t.Errorf("%s: expected %d, got %d",
				name, want, got)
		}
	}
}
