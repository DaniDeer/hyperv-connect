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
	"github.com/DaniDeer/hyperv-connect/internal/relay"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestObservedConnectionFailureContracts(t *testing.T) {
	injectedErr := errors.New("injected transport failure")

	tests := []struct {
		name         string
		err          error
		cancel       bool
		returnTarget bool
		want         observability.Outcome
	}{
		{
			name: "native failure",
			err:  injectedErr,
			want: observability.OutcomeConnectError,
		},
		{
			name: "transport timeout",
			err:  context.DeadlineExceeded,
			want: observability.OutcomeConnectError,
		},
		{
			name: "transport internal cancellation",
			err:  context.Canceled,
			want: observability.OutcomeConnectError,
		},
		{
			name:   "runtime cancellation",
			err:    context.Canceled,
			cancel: true,
			want:   observability.OutcomeCancelled,
		},
		{
			name:   "independent failure during shutdown",
			err:    injectedErr,
			cancel: true,
			want:   observability.OutcomeConnectError,
		},
		{
			name: "invalid nil connection",
			want: observability.OutcomeConnectError,
		},
		{
			name:         "connection returned with error",
			err:          injectedErr,
			returnTarget: true,
			want:         observability.OutcomeConnectError,
		},
	}

	for _, protocol := range []observability.Protocol{
		observability.ProtocolTCP,
		observability.ProtocolUDP,
	} {
		t.Run(protocol.String(), func(t *testing.T) {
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
							t.Error(err)
						}
					})

					observer, err := observability.NewFlowObserver(
						local.Telemetry(),
					)
					if err != nil {
						t.Fatal(err)
					}

					parent, cancel := context.WithCancel(
						context.Background(),
					)
					defer cancel()

					ctx, flow := observer.StartFlow(
						parent,
						protocol,
					)

					outcome := observability.OutcomeRelayError

					defer func() {
						flow.Finish(
							outcome,
							observability.Transfer{},
						)
					}()

					const authorized = "192.0.2.10:443"

					destination := netip.MustParseAddrPort(
						authorized,
					)

					p, err := policy.NewWithUDP(
						authorized,
						authorized,
					)
					if err != nil {
						t.Fatal(err)
					}

					var relayErr error
					var connectCalls int
					var sentinel error

					switch protocol {
					case observability.ProtocolTCP:
						sentinel = ErrStreamConnect

						guest := &testRelayConnection{}
						target := &testRelayConnection{}

						tr := testExternalTransport{
							connect: func(
								context.Context,
								netip.AddrPort,
							) (relay.Connection, error) {
								connectCalls++

								if tc.cancel {
									cancel()
								}

								if tc.returnTarget {
									return target, tc.err
								}

								return nil, tc.err
							},
						}

						_, relayErr = ServeObservedRelay(
							ctx,
							guest,
							destination,
							p,
							tr,
							time.Second,
							flow,
						)

						if !guest.closed {
							t.Fatal("TCP guest was not closed")
						}

						if target.closed != tc.returnTarget {
							t.Fatal("incorrect TCP target ownership")
						}

					case observability.ProtocolUDP:
						sentinel = ErrDatagramConnect

						guest := newDatagramAuthorizationEndpoint()
						target := newDatagramAuthorizationEndpoint()

						defer testutil.CloseResource(t, guest)
						defer testutil.CloseResource(t, target)

						tr := &datagramAuthorizationTransport{
							connect: func(
								context.Context,
								netip.AddrPort,
							) (relay.DatagramConnection, error) {
								connectCalls++

								if tc.cancel {
									cancel()
								}

								if tc.returnTarget {
									return target, tc.err
								}

								return nil, tc.err
							},
						}

						_, relayErr = ServeObservedDatagramRelay(
							ctx,
							guest,
							destination,
							p,
							tr,
							time.Second,
							flow,
						)

						if guest.Context().Err() == nil {
							t.Fatal("UDP guest was not closed")
						}

						closed := target.Context().Err() != nil

						if closed != tc.returnTarget {
							t.Fatal("incorrect UDP target ownership")
						}

						if tr.udpCalls != 1 || tr.tcpCalls != 0 {
							t.Fatal("incorrect UDP transport invocation")
						}
					}

					if connectCalls != 1 {
						t.Fatalf("expected one connect call, got %d",
							connectCalls)
					}

					if !errors.Is(relayErr, sentinel) {
						t.Fatalf("missing connection error category: %v",
							relayErr)
					}

					if tc.err != nil &&
						!errors.Is(relayErr, tc.err) {
						t.Fatal("original transport error was lost")
					}

					outcome = ClassifyOutcome(ctx, relayErr)

					if outcome != tc.want {
						t.Fatalf("expected outcome %s, got %s",
							tc.want.String(),
							outcome.String())
					}

					assertObservedConnectionMetric(
						t,
						local,
						protocol,
						tc.want,
					)
				})
			}
		})
	}
}

func assertObservedConnectionMetric(
	t *testing.T,
	local *observability.Local,
	protocol observability.Protocol,
	outcome observability.Outcome,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	snapshot, err := local.Collect(ctx)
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

			if instrument.Unit != "s" {
				t.Fatal("incorrect connection duration unit")
			}

			histogram, ok :=
				instrument.Data.(metricdata.Histogram[float64])

			if !ok {
				t.Fatal("unexpected metric aggregation")
			}

			for _, point := range histogram.DataPoints {
				count += point.Count

				p, ok := point.Attributes.Value(
					attribute.Key("protocol"),
				)

				if !ok || p.AsString() != protocol.String() {
					t.Fatal("incorrect protocol attribute")
				}

				o, ok := point.Attributes.Value(
					attribute.Key("outcome"),
				)

				if !ok || o.AsString() != outcome.String() {
					t.Fatalf("incorrect metric outcome: %v", o)
				}

				if point.Sum < 0 {
					t.Fatal("negative connection duration")
				}
			}
		}
	}

	if count != 1 {
		t.Fatalf("expected one connection measurement, got %d",
			count)
	}
}
