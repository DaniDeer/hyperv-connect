package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

func TestRuntimePeriodicCollectionDisabled(t *testing.T) {
	tests := []struct {
		name    string
		metrics config.MetricsConfig
	}{
		{
			name: "default settings",
		},
		{
			name: "explicit disabled",
			metrics: config.MetricsConfig{
				Output: config.MetricOutputNone,
			},
		},
		{
			name: "shutdown only",
			metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				OnShutdown: true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sink := &runtimePeriodicSink{}

			r := newPeriodicRuntimeTest(
				t,
				tc.metrics,
				sink,
			)

			r.startPeriodicCollection()

			done := make(chan struct{})

			go func() {
				r.workers.Wait()
				close(done)
			}()

			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("disabled configuration started a worker")
			}

			if len(sink.snapshot()) != 0 {
				t.Fatal("disabled periodic output emitted data")
			}
		})
	}
}

func TestRuntimePeriodicCollectionPreCancelled(t *testing.T) {
	sink := &runtimePeriodicSink{}

	r := newPeriodicRuntimeTest(
		t,
		config.MetricsConfig{
			Output:   config.MetricOutputLocal,
			Interval: "5s",
		},
		sink,
	)

	r.lifecycle.Stop()

	r.startPeriodicCollection()

	done := make(chan struct{})

	go func() {
		r.workers.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled runtime started a persistent worker")
	}

	if len(sink.snapshot()) != 0 {
		t.Fatal("cancelled runtime produced output")
	}
}

func TestRuntimePeriodicCollectionShutdown(t *testing.T) {
	sink := &runtimePeriodicSink{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}

	r := newPeriodicRuntimeTest(
		t,
		config.MetricsConfig{
			Output:   config.MetricOutputLocal,
			Interval: "5s",
		},
		sink,
	)

	var releaseOnce sync.Once

	release := func() {
		releaseOnce.Do(func() {
			close(sink.release)
		})
	}

	t.Cleanup(release)

	provider := r.telemetry

	r.startPeriodicCollection()

	select {
	case <-sink.entered:
	case <-time.After(15 * time.Second):
		t.Fatal("periodic worker did not emit a snapshot")
	}

	// Keep the worker blocked inside the logging sink.
	// Shutdown must fail without releasing its provider.
	err := r.shutdown(nil, 100*time.Millisecond)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected shutdown result: %v", err)
	}

	if r.telemetry != provider {
		t.Fatal("provider released before worker termination")
	}

	if r.flowObserver == nil ||
		r.tcpAudit == nil ||
		r.udpAudit == nil ||
		len(r.auditRegistrations) != 2 {
		t.Fatal("telemetry resources released prematurely")
	}

	// The provider must remain usable after the failed drain.
	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)

	_, err = provider.Collect(ctx)
	cancel()

	if err != nil {
		t.Fatalf("provider was not preserved: %v", err)
	}

	release()

	done := make(chan struct{})

	go func() {
		r.workers.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not terminate after sink release")
	}

	raw := bytes.TrimSpace(sink.snapshot())

	if bytes.Contains(raw, []byte("\n")) {
		t.Fatal("unexpected additional output after cancellation")
	}

	var entry struct {
		Message  string                           `json:"msg"`
		Trigger  string                           `json:"trigger"`
		Snapshot observability.DiagnosticSnapshot `json:"snapshot"`
	}

	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}

	if entry.Message != "metrics.snapshot" ||
		entry.Trigger != "periodic" ||
		entry.Snapshot.Service != "hyperv-connect" {
		t.Fatal("invalid runtime diagnostic output")
	}

	// Network runtime shutdown is not retried here.
	// The worker has drained, so telemetry can now be released.
	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}

	if r.telemetry != nil ||
		r.flowObserver != nil ||
		r.tcpAudit != nil ||
		r.udpAudit != nil ||
		len(r.auditRegistrations) != 0 {
		t.Fatal("telemetry resources remained after cleanup")
	}

	if _, err := provider.Collect(
		context.Background(),
	); err == nil {
		t.Fatal("provider remained usable after shutdown")
	}
}
