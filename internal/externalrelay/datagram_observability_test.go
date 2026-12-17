package externalrelay

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestObservedDatagramRelayConnectionMetrics(t *testing.T) {
	const authorized = "192.0.2.10:53"

	transportErr := errors.New("injected connection failure")

	tests := []struct {
		name          string
		destination   string
		transportErr  error
		cancelled     bool
		wantConnect   bool
		wantConnError bool
	}{
		{
			name:          "native connection failure",
			destination:   authorized,
			transportErr:  transportErr,
			wantConnect:   true,
			wantConnError: true,
		},
		{
			name:          "invalid transport response",
			destination:   authorized,
			wantConnect:   true,
			wantConnError: true,
		},
		{
			name:        "policy denial",
			destination: "192.0.2.11:53",
		},
		{
			name:        "pre-cancelled context",
			destination: authorized,
			cancelled:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			local := observability.NewLocal(nil)

			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(
					context.Background(),
					5*time.Second,
				)
				defer cancel()

				if err := local.Shutdown(ctx); err != nil {
					t.Errorf("shutdown telemetry: %v", err)
				}
			})

			observer, err := observability.NewFlowObserver(
				local.Telemetry(),
			)
			if err != nil {
				t.Fatal(err)
			}

			p, err := policy.NewWithUDP("", authorized)
			if err != nil {
				t.Fatal(err)
			}

			parent, cancel := context.WithCancel(
				context.Background(),
			)
			defer cancel()

			ctx, flow := observer.StartFlow(
				parent,
				observability.ProtocolUDP,
			)

			defer flow.Finish(
				observability.OutcomeCancelled,
				observability.Transfer{},
			)

			if tc.cancelled {
				cancel()
			}

			guest := newDatagramAuthorizationEndpoint()
			defer testutil.CloseResource(t, guest)

			tr := &datagramAuthorizationTransport{
				err: tc.transportErr,
			}

			_, err = ServeObservedDatagramRelay(
				ctx,
				guest,
				netip.MustParseAddrPort(tc.destination),
				p,
				tr,
				time.Second,
				flow,
			)

			if err == nil {
				t.Fatal("expected external relay error")
			}

			if errors.Is(err, ErrDatagramConnect) != tc.wantConnError {
				t.Fatalf("incorrect error classification: %v", err)
			}

			if tc.transportErr != nil &&
				!errors.Is(err, tc.transportErr) {
				t.Fatal("original transport error was lost")
			}

			if tc.cancelled &&
				!errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected cancellation error: %v", err)
			}

			wantCalls := 0
			if tc.wantConnect {
				wantCalls = 1
			}

			if tr.udpCalls != wantCalls || tr.tcpCalls != 0 {
				t.Fatal("unexpected transport invocation")
			}

			if guest.Context().Err() == nil {
				t.Fatal("guest endpoint was not closed")
			}

			collectCtx, collectCancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer collectCancel()

			snapshot, err := local.Collect(collectCtx)
			if err != nil {
				t.Fatal(err)
			}

			var count uint64

			for _, scope := range snapshot.ScopeMetrics {
				for _, instrument := range scope.Metrics {
					if instrument.Name !=
						"hyperv_connect.transport.connect.duration" {
						continue
					}

					histogram, ok := instrument.Data.(metricdata.Histogram[float64])
					if !ok {
						t.Fatal("unexpected connection aggregation")
					}

					if instrument.Unit != "s" {
						t.Fatal("unexpected connection duration unit")
					}

					for _, point := range histogram.DataPoints {
						count += point.Count

						protocol, ok := point.Attributes.Value(
							attribute.Key("protocol"),
						)

						if !ok || protocol.AsString() != "udp" {
							t.Fatal("incorrect protocol attribute")
						}

						outcome, ok := point.Attributes.Value(
							attribute.Key("outcome"),
						)

						if !ok ||
							outcome.AsString() != "connect_error" {
							t.Fatal("incorrect outcome attribute")
						}

						if point.Sum < 0 {
							t.Fatal("negative connection duration")
						}
					}
				}
			}

			if count != uint64(wantCalls) {
				t.Fatalf(
					"expected %d connection measurements, got %d",
					wantCalls,
					count,
				)
			}
		})
	}
}
