package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// periodicTestSink provides concurrency-safe access to
// structured log output while the collection worker runs.
type periodicTestSink struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	events chan struct{}
}

func (s *periodicTestSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	n, err := s.buffer.Write(p)
	s.mu.Unlock()

	select {
	case s.events <- struct{}{}:
	default:
	}

	return n, err
}

func (s *periodicTestSink) snapshot() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	return bytes.Clone(s.buffer.Bytes())
}

func newPeriodicTestLocal(
	t *testing.T,
	level slog.Level,
) (*Local, *periodicTestSink) {
	t.Helper()

	sink := &periodicTestSink{
		events: make(chan struct{}, 1),
	}

	local := NewLocal(
		slog.New(
			slog.NewJSONHandler(
				sink,
				&slog.HandlerOptions{
					Level: level,
				},
			),
		),
	)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		if err := local.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})

	return local, sink
}

type periodicTestLogEntry struct {
	Level     string             `json:"level"`
	Message   string             `json:"msg"`
	Component string             `json:"component"`
	Trigger   string             `json:"trigger"`
	Snapshot  DiagnosticSnapshot `json:"snapshot"`
}

func readPeriodicTestEntries(
	t *testing.T,
	sink *periodicTestSink,
) []periodicTestLogEntry {
	t.Helper()

	raw := bytes.TrimSpace(sink.snapshot())

	if len(raw) == 0 {
		return nil
	}

	var entries []periodicTestLogEntry

	for _, line := range bytes.Split(raw, []byte("\n")) {
		var entry periodicTestLogEntry

		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}

		entries = append(entries, entry)
	}

	return entries
}

func waitForPeriodicEntries(
	t *testing.T,
	sink *periodicTestSink,
	minimum int,
) []periodicTestLogEntry {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	for {
		entries := readPeriodicTestEntries(t, sink)

		if len(entries) >= minimum {
			return entries
		}

		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for periodic output")

		case <-sink.events:
		}
	}
}

// startPeriodicTestWorker owns cancellation and joins the
// worker before the provider cleanup executes.
func startPeriodicTestWorker(
	t *testing.T,
	local *Local,
	interval time.Duration,
) func() {
	t.Helper()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	done := make(chan struct{})
	var workerErr error

	go func() {
		defer close(done)

		workerErr = local.RunPeriodicSnapshots(
			ctx,
			interval,
		)
	}()

	stop := func() {
		cancel()

		select {
		case <-done:
			if workerErr != nil {
				t.Error(workerErr)
			}

		case <-time.After(5 * time.Second):
			t.Error("periodic worker did not terminate")
		}
	}

	t.Cleanup(stop)

	return stop
}

func TestPeriodicSnapshotsInvalidInterval(t *testing.T) {
	local, sink := newPeriodicTestLocal(
		t,
		slog.LevelInfo,
	)

	for _, interval := range []time.Duration{
		0,
		-time.Second,
	} {
		err := local.RunPeriodicSnapshots(
			context.Background(),
			interval,
		)

		if err == nil {
			t.Fatal("invalid interval accepted")
		}
	}

	if len(sink.snapshot()) != 0 {
		t.Fatal("invalid interval produced output")
	}
}

func TestPeriodicSnapshotsPreCancelled(t *testing.T) {
	local, sink := newPeriodicTestLocal(
		t,
		slog.LevelInfo,
	)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	if err := local.RunPeriodicSnapshots(
		ctx,
		time.Millisecond,
	); err != nil {
		t.Fatal(err)
	}

	if len(sink.snapshot()) != 0 {
		t.Fatal("cancelled worker produced output")
	}
}

func TestPeriodicSnapshotsLifecycle(t *testing.T) {
	local, sink := newPeriodicTestLocal(
		t,
		slog.LevelInfo,
	)

	var collections atomic.Uint64
	var active atomic.Int32
	var overlapping atomic.Bool

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		func() uint64 {
			if active.Add(1) != 1 {
				overlapping.Store(true)
			}

			defer active.Add(-1)

			// Deliberately exceed the ticker interval.
			time.Sleep(3 * time.Millisecond)

			return collections.Add(1)
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	stop := startPeriodicTestWorker(
		t,
		local,
		time.Millisecond,
	)

	waitForPeriodicEntries(t, sink, 3)

	stop()

	entries := readPeriodicTestEntries(t, sink)

	if len(entries) < 3 {
		t.Fatal("missing periodic snapshots")
	}

	if overlapping.Load() {
		t.Fatal("periodic collections overlapped")
	}

	if active.Load() != 0 {
		t.Fatal("collection remained active after worker exit")
	}

	var previous int64

	for _, entry := range entries {
		if entry.Message != "metrics.snapshot" ||
			entry.Level != "INFO" ||
			entry.Component != "observability" ||
			entry.Trigger != "periodic" {
			t.Fatal("unexpected periodic log entry")
		}

		if len(entry.Snapshot.Metrics) != 1 {
			t.Fatal("unexpected metric series")
		}

		point := entry.Snapshot.Metrics[0]

		if point.Name != "hyperv_connect.audit.suppressed" ||
			point.Value == nil {
			t.Fatal("missing audit suppression metric")
		}

		if *point.Value <= previous {
			t.Fatal("cumulative metric did not increase")
		}

		previous = *point.Value
	}

	before := sink.snapshot()
	beforeCollections := collections.Load()

	time.Sleep(5 * time.Millisecond)

	if !bytes.Equal(before, sink.snapshot()) {
		t.Fatal("output continued after worker termination")
	}

	if collections.Load() != beforeCollections {
		t.Fatal("collection continued after worker termination")
	}
}

func TestPeriodicSnapshotsContinueAfterFailure(t *testing.T) {
	local, sink := newPeriodicTestLocal(
		t,
		slog.LevelInfo,
	)

	// A deliberately invalid attribute causes snapshot
	// validation to fail during every collection.
	counter, err := local.Telemetry().Meter().Int64Counter(
		"hyperv_connect.flow.requests",
	)
	if err != nil {
		t.Fatal(err)
	}

	counter.Add(
		context.Background(),
		1,
		metric.WithAttributes(
			attribute.String(
				"protocol",
				diagnosticSensitiveMarker,
			),
		),
	)

	stop := startPeriodicTestWorker(
		t,
		local,
		time.Millisecond,
	)

	waitForPeriodicEntries(t, sink, 3)

	stop()

	entries := readPeriodicTestEntries(t, sink)

	if len(entries) < 3 {
		t.Fatal("worker did not continue after collection failure")
	}

	for _, entry := range entries {
		if entry.Message != "metrics.collection.failed" ||
			entry.Level != "WARN" ||
			entry.Component != "observability" ||
			entry.Trigger != "periodic" {
			t.Fatal("unexpected collection failure output")
		}
	}

	if bytes.Contains(
		sink.snapshot(),
		[]byte(diagnosticSensitiveMarker),
	) {
		t.Fatal("collection failure disclosed sensitive data")
	}
}

func TestPeriodicSnapshotsDisabledLogLevel(t *testing.T) {
	local, sink := newPeriodicTestLocal(
		t,
		slog.LevelWarn,
	)

	var collections atomic.Uint64

	registration, err := RegisterAuditMetrics(
		local.Telemetry(),
		ProtocolTCP,
		func() uint64 {
			return collections.Add(1)
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := registration.Unregister(); err != nil {
			t.Error(err)
		}
	})

	stop := startPeriodicTestWorker(
		t,
		local,
		time.Millisecond,
	)

	time.Sleep(10 * time.Millisecond)

	stop()

	if collections.Load() != 0 {
		t.Fatal("disabled output collected metrics")
	}

	if len(sink.snapshot()) != 0 {
		t.Fatal("disabled output produced log entries")
	}
}
