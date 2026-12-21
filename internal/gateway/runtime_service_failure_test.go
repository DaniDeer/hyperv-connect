package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

func TestRuntimeServiceUnexpectedTermination(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		reason string
	}{
		{
			name:   "unexpected exit",
			reason: "unexpected_exit",
		},
		{
			name:   "serve failure",
			err:    errors.New("sensitive-service-error"),
			reason: "serve_failed",
		},
		{
			name:   "unexpected socket closure",
			err:    net.ErrClosed,
			reason: "serve_failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sink := &flowLogSink{}

			r := &Runtime{
				lifecycle: lifecycle.New(t.Context()),
				logger: slog.New(
					slog.NewJSONHandler(sink, nil),
				),
			}

			r.startServiceWorker(
				r.serviceLogger("udp", "udp"),
				func() error {
					return tt.err
				},
			)

			r.workers.Wait()

			if cause := context.Cause(
				r.lifecycle.Context(),
			); !errors.Is(cause, ErrRuntimeServiceFailure) {
				t.Fatalf("unexpected runtime cause: %v", cause)
			}

			_, release, err := r.lifecycle.Acquire()
			if err == nil {
				release()
				t.Fatal("handler admitted after service failure")
			}

			r.lifecycle.Stop()

			if !errors.Is(
				context.Cause(r.lifecycle.Context()),
				ErrRuntimeServiceFailure,
			) {
				t.Fatal("service failure cause was overwritten")
			}

			raw := sink.snapshot()

			if !bytes.Contains(raw, []byte(`"msg":"service.failed"`)) {
				t.Fatal("missing service failure event")
			}

			if !bytes.Contains(raw, []byte(`"reason":"`+tt.reason+`"`)) {
				t.Fatal("missing service failure reason")
			}

			if bytes.Contains(raw, []byte("sensitive-service-error")) {
				t.Fatal("underlying service error leaked")
			}
		})
	}
}

func TestRuntimeServiceExpectedTermination(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "clean exit"},
		{name: "closed socket", err: net.ErrClosed},
		{name: "cancelled", err: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &flowLogSink{}

			r := &Runtime{
				lifecycle: lifecycle.New(t.Context()),
				logger: slog.New(
					slog.NewJSONHandler(sink, nil),
				),
			}

			r.startServiceWorker(
				r.serviceLogger("udp", "udp"),
				func() error {
					<-r.lifecycle.Context().Done()
					return tt.err
				},
			)

			r.lifecycle.Stop()
			r.workers.Wait()

			if !errors.Is(
				context.Cause(r.lifecycle.Context()),
				context.Canceled,
			) {
				t.Fatal("normal cancellation was reclassified")
			}

			raw := sink.snapshot()

			if bytes.Contains(raw, []byte(`"msg":"service.failed"`)) {
				t.Fatal("normal shutdown reported as service failure")
			}

			if !bytes.Contains(raw, []byte(`"msg":"service.stopped"`)) {
				t.Fatal("missing expected service shutdown event")
			}
		})
	}
}

func TestRuntimeServiceFailureClosesTransport(t *testing.T) {
	p, err := policy.NewWithUDP("", "")
	if err != nil {
		t.Fatal(err)
	}

	r, err := NewRuntime(
		t.Context(),
		p,
		ForwardingExternalTest,
		&securityProbeTransport{},
		config.TelemetrySettings{},
		slog.New(slog.DiscardHandler),
		config.ResourceSettings{},
	)

	guest, host := net.Pipe()

	t.Cleanup(func() {
		_ = guest.Close()
		_ = host.Close()

		if err := r.Shutdown(host); err != nil {
			t.Errorf("runtime shutdown: %v", err)
		}

		if r.lifecycle.Active() != 0 {
			t.Error("remaining active handlers")
		}

		if r.telemetry != nil {
			t.Error("remaining telemetry resources")
		}
	})

	if err != nil {
		t.Fatal(err)
	}

	if err := guest.SetDeadline(
		time.Now().Add(5 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	trigger := make(chan struct{})

	r.startServiceWorker(
		r.serviceLogger("udp", "udp"),
		func() error {
			select {
			case <-trigger:
				return net.ErrClosed
			case <-r.lifecycle.Context().Done():
				return nil
			}
		},
	)

	result := make(chan error, 1)

	go func() {
		result <- r.Serve(host)
	}()

	request := "POST /connect HTTP/1.1\r\n" +
		"Host: hyperv-connect\r\n" +
		"Content-Length: 0\r\n\r\n"

	if _, err := io.WriteString(guest, request); err != nil {
		t.Fatal(err)
	}

	close(trigger)

	select {
	case err := <-result:
		if !errors.Is(err, ErrRuntimeServiceFailure) {
			t.Fatalf("unexpected transport termination: %v", err)
		}

		if got := TransportEndReason(err, false); got != "service_failed" {
			t.Fatalf("unexpected transport end reason: %s", got)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("service failure did not terminate transport")
	}

	if t.Context().Err() != nil {
		t.Fatal("service failure cancelled parent context")
	}
}
