package externalrelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

type testExternalTransport struct {
	connect func(
		context.Context,
		netip.AddrPort,
	) (relay.Connection, error)
}

func (t testExternalTransport) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	return t.connect(ctx, destination)
}

func (t testExternalTransport) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	return nil, fmt.Errorf("UDP not supported by this transport")
}

func TestExternalRelayDeniedDestination(t *testing.T) {
	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort(
		"192.0.2.20:443",
	)

	guest := &testRelayConnection{}

	transport := testExternalTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.Connection, error) {
			t.Fatal("transport called for denied destination")
			return nil, nil
		},
	}

	_, err = ServeRelay(
		context.Background(),
		guest,
		destination,
		p,
		transport,
	)

	if err == nil {
		t.Fatal("expected destination rejection")
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

func TestExternalRelayMissingTransport(t *testing.T) {
	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	guest := &testRelayConnection{}

	_, err = ServeRelay(
		context.Background(),
		guest,
		netip.MustParseAddrPort("192.0.2.10:443"),
		p,
		nil,
	)

	if err == nil {
		t.Fatal("expected missing transport rejection")
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

func TestExternalRelayCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	guest := &testRelayConnection{}

	transport := testExternalTransport{
		connect: func(
			context.Context,
			netip.AddrPort,
		) (relay.Connection, error) {
			t.Fatal("transport called after cancellation")
			return nil, nil
		},
	}

	_, err = ServeRelay(
		ctx,
		guest,
		netip.MustParseAddrPort("192.0.2.10:443"),
		p,
		transport,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}

	if !guest.closed {
		t.Fatal("guest connection was not closed")
	}
}

type testRelayConnection struct {
	relay.Connection
	closed bool
}

func (c *testRelayConnection) Close() error {
	c.closed = true
	return nil
}

func TestExternalRelayTCPTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	local := observability.NewLocal(nil)

	t.Cleanup(func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer shutdownCancel()

		if err := local.Shutdown(shutdownCtx); err != nil {
			t.Error(err)
		}
	})

	observer, err := observability.NewFlowObserver(
		local.Telemetry(),
	)
	if err != nil {
		t.Fatal(err)
	}

	p, err := policy.New("192.0.2.10:443")
	if err != nil {
		t.Fatal(err)
	}

	destination := netip.MustParseAddrPort(
		"192.0.2.10:443",
	)

	listener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, listener)

	dialer := net.Dialer{}

	conn, err := dialer.DialContext(
		ctx,
		"tcp4",
		listener.Addr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	client := conn.(*net.TCPConn)
	defer testutil.CloseResource(t, client)

	guest, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, guest)

	targetListener, err := net.ListenTCP(
		"tcp4",
		&net.TCPAddr{
			IP: net.IPv4(127, 0, 0, 1),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, targetListener)

	deadline, _ := ctx.Deadline()

	if err := client.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := targetListener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	transport := testExternalTransport{
		connect: func(
			ctx context.Context,
			requested netip.AddrPort,
		) (relay.Connection, error) {
			if requested != destination {
				return nil, &net.AddrError{
					Err:  "unexpected destination",
					Addr: requested.String(),
				}
			}

			conn, err := dialer.DialContext(
				ctx,
				"tcp4",
				targetListener.Addr().String(),
			)
			if err != nil {
				return nil, err
			}

			return conn.(*net.TCPConn), nil
		},
	}

	type outcome struct {
		result relay.Result
		err    error
	}

	relayDone := make(chan outcome, 1)

	observer.Requested(ctx, observability.ProtocolTCP)

	flowCtx, flow := observer.StartFlow(
		ctx,
		observability.ProtocolTCP,
	)

	go func() {
		result, err := ServeObservedRelay(
			flowCtx,
			guest,
			destination,
			p,
			transport,
			0,
			flow,
		)

		flow.Finish(
			ClassifyOutcome(flowCtx, err),
			observability.Transfer{
				SentBytes:     result.LeftToRight,
				ReceivedBytes: result.RightToLeft,
			},
		)

		relayDone <- outcome{
			result: result,
			err:    err,
		}
	}()

	service, err := targetListener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, service)

	if err := service.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	request := "external relay request"
	response := "external relay response"

	if _, err := io.WriteString(client, request); err != nil {
		t.Fatal(err)
	}

	if err := client.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	received, err := io.ReadAll(service)
	if err != nil {
		t.Fatal(err)
	}

	if string(received) != request {
		t.Fatalf("unexpected request: %q", received)
	}

	if _, err := io.WriteString(service, response); err != nil {
		t.Fatal(err)
	}

	if err := service.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	received, err = io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}

	if string(received) != response {
		t.Fatalf("unexpected response: %q", received)
	}

	select {
	case completed := <-relayDone:
		if completed.err != nil {
			t.Fatal(completed.err)
		}

		if completed.result.LeftToRight != int64(len(request)) {
			t.Fatalf(
				"unexpected request byte count: %d",
				completed.result.LeftToRight,
			)
		}

		if completed.result.RightToLeft != int64(len(response)) {
			t.Fatalf(
				"unexpected response byte count: %d",
				completed.result.RightToLeft,
			)
		}

	case <-ctx.Done():
		t.Fatal("relay did not terminate:", ctx.Err())
	}

	assertObservedConnectionMetric(
		t,
		local,
		observability.ProtocolTCP,
		observability.OutcomeSuccess,
	)

	assertObservedTransferMetrics(
		t,
		local,
		observability.ProtocolTCP,
		observability.OutcomeSuccess,
		observability.Transfer{
			SentBytes:     int64(len(request)),
			ReceivedBytes: int64(len(response)),
		},
	)
}

// assertObservedTransferMetrics verifies completed flow accounting
// using actual SDK metric collection.
func assertObservedTransferMetrics(
	t *testing.T,
	local *observability.Local,
	protocol observability.Protocol,
	outcome observability.Outcome,
	transfer observability.Transfer,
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

	values := make(map[string]int64)
	seen := make(map[string]bool)

	for _, scope := range snapshot.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				continue
			}

			for _, point := range sum.DataPoints {
				p, ok := point.Attributes.Value(
					attribute.Key("protocol"),
				)

				if !ok || p.AsString() != protocol.String() {
					continue
				}

				key := instrument.Name

				switch instrument.Name {
				case "hyperv_connect.flow.requests",
					"hyperv_connect.flow.active":

				case "hyperv_connect.flow.completed":
					o, ok := point.Attributes.Value(
						attribute.Key("outcome"),
					)

					if !ok || o.AsString() != outcome.String() {
						t.Fatal("unexpected completion outcome")
					}

				case "hyperv_connect.flow.bytes",
					"hyperv_connect.flow.datagrams":

					direction, ok := point.Attributes.Value(
						attribute.Key("direction"),
					)
					if !ok {
						t.Fatal("missing transfer direction")
					}

					key += "." + direction.AsString()

				default:
					continue
				}

				values[key] += point.Value
				seen[key] = true
			}
		}
	}

	expected := map[string]int64{
		"hyperv_connect.flow.requests":       1,
		"hyperv_connect.flow.active":         0,
		"hyperv_connect.flow.completed":      1,
		"hyperv_connect.flow.bytes.outbound": transfer.SentBytes,
		"hyperv_connect.flow.bytes.inbound":  transfer.ReceivedBytes,
	}

	if protocol == observability.ProtocolUDP {
		expected["hyperv_connect.flow.datagrams.outbound"] =
			transfer.SentDatagrams

		expected["hyperv_connect.flow.datagrams.inbound"] =
			transfer.ReceivedDatagrams
	}

	for key, want := range expected {
		if !seen[key] {
			t.Errorf("missing metric series: %s", key)
			continue
		}

		if got := values[key]; got != want {
			t.Errorf("%s: expected %d, got %d", key, want, got)
		}
	}

	if protocol == observability.ProtocolTCP {
		if seen["hyperv_connect.flow.datagrams.outbound"] ||
			seen["hyperv_connect.flow.datagrams.inbound"] {
			t.Fatal("unexpected TCP datagram metrics")
		}
	}
}
