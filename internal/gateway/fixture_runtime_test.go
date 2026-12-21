package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// testRuntimeFixture owns the resources of one test runtime.
type testRuntimeFixture struct {
	ctx          context.Context
	cancel       context.CancelFunc
	deadline     time.Time
	runtime      *Runtime
	guest        net.Conn
	host         net.Conn
	workers      sync.WaitGroup
	quiesceOnce  sync.Once
	shutdownOnce sync.Once
	shutdownErr  error
}

func newTestRuntimeFixture(
	t testing.TB,
	parent context.Context,
	p policy.Policy,
	provider transport.Transport,
) *testRuntimeFixture {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		parent,
		10*time.Second,
	)

	return newTestRuntimeFixtureWithContext(
		t, ctx, cancel, p, provider,
	)
}

// newTestRuntimeFixtureWithContext adopts an existing test context
// and its cancellation function for shared lifecycle management.
func newTestRuntimeFixtureWithContext(
	t testing.TB,
	ctx context.Context,
	cancel context.CancelFunc,
	p policy.Policy,
	provider transport.Transport,
) *testRuntimeFixture {
	t.Helper()

	return newTestRuntimeFixtureWithResources(
		t, ctx, cancel, p, provider, config.ResourceSettings{},
	)
}

func newTestRuntimeFixtureWithResources(
	t testing.TB,
	ctx context.Context,
	cancel context.CancelFunc,
	p policy.Policy,
	provider transport.Transport,
	resources config.ResourceSettings,
) *testRuntimeFixture {
	t.Helper()

	guest, host := net.Pipe()
	deadline, _ := ctx.Deadline()

	f := &testRuntimeFixture{
		ctx:      ctx,
		cancel:   cancel,
		deadline: deadline,
		guest:    guest,
		host:     host,
	}

	t.Cleanup(func() { //nolint:contextcheck // Runtime cleanup follows fixture cancellation.
		f.quiesce()

		if f.runtime == nil {
			return
		}

		if err := f.shutdown(); err != nil {
			t.Errorf("runtime shutdown: %v", err)
		}

		if f.runtime.lifecycle.Active() != 0 {
			t.Error("remaining active handlers")
		}
	})

	r, err := NewRuntime(
		ctx,
		p,
		ForwardingExternalTest,
		provider,
		config.TelemetrySettings{},
		slog.New(slog.DiscardHandler),
		resources,
	)

	f.runtime = r

	if err != nil {
		t.Fatal(err)
	}

	if err := guest.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := host.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	f.workers.Add(1)

	go func() {
		defer f.workers.Done()

		if err := r.Serve(host); err != nil && //nolint:contextcheck // Transport inherits the runtime-owned context.
			ctx.Err() == nil &&
			r.lifecycle.Context().Err() == nil {
			t.Errorf("runtime transport: %v", err)
		}
	}()

	request := "POST /connect HTTP/1.1\r\n" +
		"Host: hyperv-connect\r\n" +
		"Content-Length: 0\r\n\r\n"

	if _, err := io.WriteString(guest, request); err != nil {
		t.Fatal(err)
	}

	return f
}

// shutdown runs production runtime shutdown exactly once.
func (f *testRuntimeFixture) shutdown() error {
	f.shutdownOnce.Do(func() {
		f.shutdownErr = f.runtime.Shutdown(f.host)
	})

	return f.shutdownErr
}

// quiesce stops transport activity while retaining telemetry
// for final test assertions.
func (f *testRuntimeFixture) quiesce() {
	f.quiesceOnce.Do(func() {
		f.cancel()

		if f.runtime != nil && f.runtime.lifecycle != nil {
			f.runtime.lifecycle.Stop()
		}

		_ = f.guest.Close()
		_ = f.host.Close()

		f.workers.Wait()
	})
}

// startEthernetClient attaches a virtual client stack.
// Call once per fixture.
func (f *testRuntimeFixture) startEthernetClient(
	t testing.TB,
) *stack.Stack {
	t.Helper()

	clientStack, clientEndpoint := newTestEthernetClient(t)

	// Drain workers before the client stack cleanup runs.
	t.Cleanup(f.quiesce)

	f.workers.Add(2)

	go func() {
		defer f.workers.Done()

		err := sendTestEthernetPackets(
			f.ctx,
			clientEndpoint,
			f.guest,
		)

		if err != nil && f.ctx.Err() == nil &&
			f.runtime.lifecycle.Context().Err() == nil {
			t.Errorf("guest transmit: %v", err)
		}
	}()

	go func() {
		defer f.workers.Done()

		err := receiveTestEthernetPackets(
			f.ctx,
			f.guest,
			clientEndpoint,
		)

		if err != nil && f.ctx.Err() == nil &&
			f.runtime.lifecycle.Context().Err() == nil {
			t.Errorf("guest receive: %v", err)
		}
	}()

	return clientStack
}

// TestRuntimeFixtureAutomaticCleanup verifies resource release
// when a test returns without explicitly stopping its runtime.
func TestRuntimeFixtureAutomaticCleanup(t *testing.T) {
	for _, tt := range []struct {
		name     string
		ethernet bool
	}{
		{name: "raw-transport"},
		{name: "ethernet-client", ethernet: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var fixture *testRuntimeFixture

			t.Run("runtime", func(t *testing.T) {
				p, err := policy.NewWithUDP("", "")
				if err != nil {
					t.Fatal(err)
				}

				fixture = newTestRuntimeFixture(
					t,
					context.Background(),
					p,
					&securityProbeTransport{},
				)

				if tt.ethernet {
					fixture.startEthernetClient(t)
				}

				// Return without explicit quiescence or shutdown.
			})

			if fixture == nil {
				t.Fatal("runtime fixture missing")
			}

			if fixture.ctx.Err() == nil {
				t.Fatal("fixture context still active")
			}

			if fixture.runtime.lifecycle.Active() != 0 {
				t.Fatal("remaining active handlers")
			}

			if fixture.runtime.telemetry != nil {
				t.Fatal("telemetry resources not released")
			}

			t.Log("PASS: Automatic runtime cleanup")
		})
	}
}
