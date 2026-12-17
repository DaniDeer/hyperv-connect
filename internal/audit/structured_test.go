package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"sync"
	"testing"

	"golang.org/x/time/rate"
)

func newStructuredTestLogger(
	t *testing.T,
	burst int,
	protocol string,
) (*Logger, *bytes.Buffer) {
	t.Helper()

	output := &bytes.Buffer{}

	sink := slog.New(
		slog.NewJSONHandler(output, nil),
	).With(
		"component", "forwarder",
		"protocol", protocol,
	)

	logger, err := NewStructured(0.001, burst, sink)
	if err != nil {
		t.Fatal(err)
	}

	return logger, output
}

func decodeStructuredEvents(
	t *testing.T,
	output *bytes.Buffer,
) []map[string]any {
	t.Helper()

	content := strings.TrimSpace(output.String())

	if content == "" {
		return nil
	}

	var events []map[string]any

	for _, line := range strings.Split(content, "\n") {
		var event map[string]any

		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid structured event: %v", err)
		}

		events = append(events, event)
	}

	return events
}

func TestStructuredLoggerAttributes(t *testing.T) {
	logger, output := newStructuredTestLogger(t, 3, "udp")

	logger.LogAttrs(
		context.Background(),
		slog.LevelInfo,
		"flow.closed",
		slog.String("outcome", "idle_timeout"),
		slog.Int64("sent_bytes", 2048),
		slog.Int64("received_bytes", 4096),
		slog.Int64("sent_datagrams", 4),
	)

	events := decodeStructuredEvents(t, output)

	if len(events) != 1 {
		t.Fatalf("expected one event, got %d", len(events))
	}

	expected := map[string]any{
		"msg":            "flow.closed",
		"level":          "INFO",
		"component":      "forwarder",
		"protocol":       "udp",
		"outcome":        "idle_timeout",
		"sent_bytes":     float64(2048),
		"received_bytes": float64(4096),
		"sent_datagrams": float64(4),
	}

	for key, want := range expected {
		if got := events[0][key]; got != want {
			t.Errorf("%s: expected %v, got %v",
				key, want, got)
		}
	}
}

func TestStructuredLoggerSuppressionRecovery(t *testing.T) {
	logger, output := newStructuredTestLogger(t, 2, "udp")

	ctx := context.Background()

	for range 10 {
		logger.LogAttrs(ctx, slog.LevelInfo, "flow.rejected")
	}

	if got := logger.SuppressedTotal(); got != 8 {
		t.Fatalf("expected 8 suppressions, got %d", got)
	}

	if got := logger.Suppressed(); got != 8 {
		t.Fatalf("expected 8 pending suppressions, got %d", got)
	}

	if got := len(decodeStructuredEvents(t, output)); got != 2 {
		t.Fatalf("expected 2 admitted events, got %d", got)
	}

	// Deterministically permit recovery without sleeping.
	logger.limiter.SetLimit(rate.Inf)

	logger.LogAttrs(ctx, slog.LevelInfo, "flow.closed")

	events := decodeStructuredEvents(t, output)

	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}

	if got := events[2]["suppressed_events"]; got != float64(8) {
		t.Fatalf("incorrect suppression report: %v", got)
	}

	if logger.Suppressed() != 0 {
		t.Fatal("pending suppressions were not reset")
	}

	if logger.SuppressedTotal() != 8 {
		t.Fatal("cumulative suppressions were incorrectly reset")
	}

	logger.LogAttrs(ctx, slog.LevelInfo, "flow.closed")

	events = decodeStructuredEvents(t, output)

	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(events))
	}

	if _, exists := events[3]["suppressed_events"]; exists {
		t.Fatal("suppression count was reported twice")
	}
}

func TestStructuredLoggerDisabledLevel(t *testing.T) {
	logger, output := newStructuredTestLogger(t, 1, "tcp")

	ctx := context.Background()

	for range 100 {
		logger.LogAttrs(ctx, slog.LevelDebug, "disabled")
	}

	logger.LogAttrs(ctx, slog.LevelInfo, "enabled")

	events := decodeStructuredEvents(t, output)

	if len(events) != 1 || events[0]["msg"] != "enabled" {
		t.Fatal("disabled events consumed logging capacity")
	}

	if logger.SuppressedTotal() != 0 ||
		logger.Suppressed() != 0 {
		t.Fatal("disabled events counted as rate-limit suppressions")
	}
}

func TestStructuredLoggerAttributeImmutability(t *testing.T) {
	logger, output := newStructuredTestLogger(t, 1, "tcp")

	ctx := context.Background()

	logger.LogAttrs(ctx, slog.LevelInfo, "admitted")
	logger.LogAttrs(ctx, slog.LevelInfo, "suppressed")

	logger.limiter.SetLimit(rate.Inf)

	backing := []slog.Attr{
		slog.String("outcome", "success"),
		slog.String("sentinel", "unchanged"),
	}

	attrs := backing[:1]

	logger.LogAttrs(
		ctx,
		slog.LevelInfo,
		"flow.closed",
		attrs...,
	)

	if !backing[1].Equal(
		slog.String("sentinel", "unchanged"),
	) {
		t.Fatal("caller attribute backing array was modified")
	}

	events := decodeStructuredEvents(t, output)

	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}

	if events[1]["suppressed_events"] != float64(1) {
		t.Fatal("missing suppression attribute")
	}
}

func TestStructuredLoggerConcurrentAccess(t *testing.T) {
	logger, output := newStructuredTestLogger(t, 10, "udp")

	ctx := context.Background()

	var workers sync.WaitGroup

	for range 20 {
		workers.Add(1)

		go func() {
			defer workers.Done()

			for range 100 {
				logger.LogAttrs(
					ctx,
					slog.LevelInfo,
					"flow.rejected",
					slog.String("reason", "policy"),
				)
			}
		}()
	}

	workers.Wait()

	events := decodeStructuredEvents(t, output)

	if len(events) != 10 {
		t.Fatalf("expected 10 emitted events, got %d",
			len(events))
	}

	if logger.SuppressedTotal() != 1990 {
		t.Fatal("incorrect cumulative suppression count")
	}

	var reported uint64

	for _, event := range events {
		if count, ok := event["suppressed_events"].(float64); ok {
			reported += uint64(count)
		}
	}

	if reported+logger.Suppressed() != 1990 {
		t.Fatal("suppression accounting mismatch")
	}

	if uint64(len(events))+logger.SuppressedTotal() != 2000 {
		t.Fatal("event accounting mismatch")
	}
}

func TestStructuredLoggerIndependentBudgets(t *testing.T) {
	tcpLogger, tcpOutput := newStructuredTestLogger(t, 2, "tcp")
	udpLogger, udpOutput := newStructuredTestLogger(t, 2, "udp")

	ctx := context.Background()

	for range 100 {
		udpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.rejected")
	}

	tcpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.closed")
	tcpLogger.LogAttrs(ctx, slog.LevelInfo, "flow.closed")

	if got := len(decodeStructuredEvents(t, tcpOutput)); got != 2 {
		t.Fatal("UDP events exhausted the TCP logging budget")
	}

	if got := len(decodeStructuredEvents(t, udpOutput)); got != 2 {
		t.Fatal("incorrect UDP logging budget")
	}

	if tcpLogger.SuppressedTotal() != 0 {
		t.Fatal("unexpected TCP suppressions")
	}

	if udpLogger.SuppressedTotal() != 98 {
		t.Fatal("incorrect UDP suppression count")
	}
}

func TestStructuredLoggerInvalidConfiguration(t *testing.T) {
	sink := slog.New(
		slog.NewJSONHandler(&bytes.Buffer{}, nil),
	)

	tests := []struct {
		rate  float64
		burst int
		sink  *slog.Logger
	}{
		{0, 10, sink},
		{-1, 10, sink},
		{1001, 10, sink},
		{math.NaN(), 10, sink},
		{math.Inf(1), 10, sink},
		{math.Inf(-1), 10, sink},
		{5, 0, sink},
		{5, -1, sink},
		{5, 10, nil},
	}

	for i, tc := range tests {
		if _, err := NewStructured(
			tc.rate,
			tc.burst,
			tc.sink,
		); err == nil {
			t.Errorf("configuration %d was accepted", i)
		}
	}
}

func TestStructuredLoggerRateBoundaries(t *testing.T) {
	sink := slog.New(
		slog.NewJSONHandler(&bytes.Buffer{}, nil),
	)

	for _, value := range []float64{0.001, 5, 1000} {
		if _, err := NewStructured(
			value,
			1,
			sink,
		); err != nil {
			t.Errorf("valid rate %v rejected: %v", value, err)
		}
	}
}
