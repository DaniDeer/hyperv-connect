package observability

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func newTestFlowObserver(
	t *testing.T,
) (*Local, *FlowObserver, *tracetest.SpanRecorder) {
	t.Helper()

	local := newTestLocal(t)

	recorder := tracetest.NewSpanRecorder()

	provider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(recorder),
	)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		if err := provider.Shutdown(ctx); err != nil {
			t.Errorf("trace provider shutdown: %v", err)
		}
	})

	o := New(Providers{
		Metrics: local.provider,
		Traces:  provider,
	})

	observer, err := NewFlowObserver(o)
	if err != nil {
		t.Fatal(err)
	}

	return local, observer, recorder
}

func TestFlowObserverTraceLifecycle(t *testing.T) {
	local, observer, recorder := newTestFlowObserver(t)

	parent, cancel := context.WithTimeout(
		context.Background(),
		time.Minute,
	)
	defer cancel()

	observer.Requested(parent, ProtocolUDP)

	ctx, flow := observer.StartFlow(parent, ProtocolUDP)

	span := trace.SpanFromContext(ctx)

	if !span.IsRecording() {
		t.Fatal("expected recording trace span")
	}

	parentDeadline, _ := parent.Deadline()
	flowDeadline, ok := ctx.Deadline()

	if !ok || !flowDeadline.Equal(parentDeadline) {
		t.Fatal("parent deadline was not preserved")
	}

	flow.Connected(
		OutcomeSuccess,
		25*time.Millisecond,
	)

	cancel()

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("parent cancellation was not propagated")
	}

	flow.Finish(
		OutcomeCancelled,
		Transfer{
			SentBytes:         1200,
			ReceivedBytes:     600,
			SentDatagrams:     2,
			ReceivedDatagrams: 1,
		},
	)

	ended := recorder.Ended()

	if len(ended) != 1 {
		t.Fatalf("expected one ended span, got %d", len(ended))
	}

	recorded := ended[0]

	if recorded.Name() != "network.flow" {
		t.Fatalf("unexpected span name: %s", recorded.Name())
	}

	if recorded.Status().Code != codes.Unset {
		t.Fatal("normal cancellation classified as trace error")
	}

	attrs := attribute.NewSet(recorded.Attributes()...)

	expected := []attribute.KeyValue{
		attribute.String("protocol", "udp"),
		attribute.String("outcome", "cancelled"),
		attribute.Int64("sent_bytes", 1200),
		attribute.Int64("received_bytes", 600),
		attribute.Int64("sent_datagrams", 2),
		attribute.Int64("received_datagrams", 1),
	}

	for _, want := range expected {
		got, ok := attrs.Value(want.Key)

		if !ok || got != want.Value {
			t.Errorf("unexpected span attribute: %s", want.Key)
		}
	}

	events := recorded.Events()

	if len(events) != 1 ||
		events[0].Name != "transport.connect" {
		t.Fatal("missing transport connection event")
	}

	eventAttrs := attribute.NewSet(events[0].Attributes...)

	outcome, ok := eventAttrs.Value(
		attribute.Key("outcome"),
	)

	if !ok || outcome.AsString() != "success" {
		t.Fatal("unexpected connection outcome")
	}

	snapshot := collectTestMetrics(t, local)

	if got := sumTestCounter(findTestCounter(
		t, snapshot, "hyperv_connect.flow.active",
	)); got != 0 {
		t.Fatalf("active flow leak: %d", got)
	}

	if got := sumTestCounter(findTestCounter(
		t, snapshot, "hyperv_connect.flow.completed",
	)); got != 1 {
		t.Fatalf("unexpected completion count: %d", got)
	}
}

func TestFlowObserverOutcomeClassification(t *testing.T) {
	tests := []struct {
		outcome Outcome
		status  codes.Code
	}{
		{OutcomeSuccess, codes.Ok},
		{OutcomeCancelled, codes.Unset},
		{OutcomeIdleTimeout, codes.Unset},
		{OutcomeConnectError, codes.Error},
		{OutcomeRelayError, codes.Error},
	}

	for _, tc := range tests {
		t.Run(tc.outcome.String(), func(t *testing.T) {
			_, observer, recorder := newTestFlowObserver(t)

			_, flow := observer.StartFlow(
				context.Background(),
				ProtocolUDP,
			)

			flow.Finish(tc.outcome, Transfer{})

			ended := recorder.Ended()

			if len(ended) != 1 {
				t.Fatal("unexpected span count")
			}

			if ended[0].Status().Code != tc.status {
				t.Fatalf("unexpected trace status: %v",
					ended[0].Status())
			}
		})
	}
}

func TestFlowObserverConcurrentCompletion(t *testing.T) {
	local, observer, recorder := newTestFlowObserver(t)

	_, flow := observer.StartFlow(
		context.Background(),
		ProtocolUDP,
	)

	var workers sync.WaitGroup

	for range 100 {
		workers.Add(1)

		go func() {
			defer workers.Done()

			flow.Finish(
				OutcomeSuccess,
				Transfer{
					SentBytes:     100,
					SentDatagrams: 1,
				},
			)
		}()
	}

	workers.Wait()

	if len(recorder.Ended()) != 1 {
		t.Fatal("flow span completed more than once")
	}

	snapshot := collectTestMetrics(t, local)

	expected := map[string]int64{
		"hyperv_connect.flow.active":    0,
		"hyperv_connect.flow.completed": 1,
		"hyperv_connect.flow.bytes":     100,
		"hyperv_connect.flow.datagrams": 1,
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

func TestFlowObserverIgnoresLateConnectionEvents(t *testing.T) {
	local, observer, recorder := newTestFlowObserver(t)

	_, flow := observer.StartFlow(
		context.Background(),
		ProtocolTCP,
	)

	flow.Finish(OutcomeCancelled, Transfer{})

	flow.Connected(
		OutcomeSuccess,
		time.Second,
	)

	flow.Finish(OutcomeSuccess, Transfer{})

	ended := recorder.Ended()

	if len(ended) != 1 {
		t.Fatal("unexpected completed span count")
	}

	if len(ended[0].Events()) != 0 {
		t.Fatal("connection event recorded after completion")
	}

	snapshot := collectTestMetrics(t, local)

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name ==
				"hyperv_connect.transport.connect.duration" {
				t.Fatal("connection metric recorded after completion")
			}
		}
	}

	completed := findTestCounter(
		t, snapshot, "hyperv_connect.flow.completed",
	)

	if sumTestCounter(completed) != 1 {
		t.Fatal("duplicate completion metric")
	}
}
