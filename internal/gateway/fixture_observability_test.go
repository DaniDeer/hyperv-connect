package gateway

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"go.opentelemetry.io/otel/metric"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

func newTestRuntimeObservability(
	t *testing.T,
) *Runtime {
	t.Helper()

	logger := testutil.NewEnabledDiscardLogger()

	r := &Runtime{
		telemetry: observability.NewLocal(logger),
	}

	t.Cleanup(func() {
		if err := r.shutdownObservability(); err != nil {
			t.Error(err)
		}
	})

	if err := r.initializeObservability(); err != nil {
		t.Fatal(err)
	}

	return r
}

// trackedMetricRegistration delegates to the actual SDK
// registration while tracking explicit deregistration.
type trackedMetricRegistration struct {
	metric.Registration
	calls int
	err   error
}

func (r *trackedMetricRegistration) Unregister() error {
	r.calls++

	err := r.Registration.Unregister()

	return errors.Join(err, r.err)
}

var _ metric.Registration = (*trackedMetricRegistration)(nil)

// runtimePeriodicSink can deliberately block snapshot output
// to validate runtime worker ownership and shutdown ordering.
type runtimePeriodicSink struct {
	mu      sync.Mutex
	buffer  bytes.Buffer
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *runtimePeriodicSink) Write(p []byte) (int, error) {
	if s.entered != nil {
		s.once.Do(func() {
			close(s.entered)
		})

		<-s.release
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buffer.Write(p)
}

func (s *runtimePeriodicSink) snapshot() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	return bytes.Clone(s.buffer.Bytes())
}

func newPeriodicRuntimeTest(
	t *testing.T,
	metrics config.MetricsConfig,
	sink *runtimePeriodicSink,
) *Runtime {
	t.Helper()

	settings, err := (config.TelemetryConfig{
		Metrics: metrics,
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	r := &Runtime{
		telemetrySettings: settings,
		lifecycle:         lifecycle.New(context.Background()),
		telemetry: observability.NewLocal(
			slog.New(slog.NewJSONHandler(sink, nil)),
		),
	}

	t.Cleanup(func() {
		r.lifecycle.Stop()
		r.workers.Wait()

		if err := r.shutdownObservability(); err != nil {
			t.Error(err)
		}
	})

	if err := r.initializeObservability(); err != nil {
		t.Fatal(err)
	}

	return r
}
