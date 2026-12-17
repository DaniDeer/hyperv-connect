package externalrelay

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/relay"
)

type datagramAuthorizationTransport struct {
	connect func(
		context.Context,
		netip.AddrPort,
	) (relay.DatagramConnection, error)

	udpCalls int
	tcpCalls int
	target   netip.AddrPort
	err      error
}

func (t *datagramAuthorizationTransport) ConnectTCP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.Connection, error) {
	t.tcpCalls++
	return nil, errors.New("unexpected TCP connection")
}

func (t *datagramAuthorizationTransport) ConnectUDP(
	ctx context.Context,
	destination netip.AddrPort,
) (relay.DatagramConnection, error) {
	t.udpCalls++
	t.target = destination
	if t.connect != nil {
		return t.connect(ctx, destination)
	}

	return nil, t.err
}

type datagramAuthorizationEndpoint struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func newDatagramAuthorizationEndpoint() *datagramAuthorizationEndpoint {
	ctx, cancel := context.WithCancel(context.Background())

	return &datagramAuthorizationEndpoint{
		ctx:    ctx,
		cancel: cancel,
	}
}

func (e *datagramAuthorizationEndpoint) Read() ([]byte, error) {
	return nil, errors.New("unexpected read")
}

func (e *datagramAuthorizationEndpoint) Write([]byte) error {
	return errors.New("unexpected write")
}

func (e *datagramAuthorizationEndpoint) Close() error {
	e.cancel()
	return nil
}

func (e *datagramAuthorizationEndpoint) Context() context.Context {
	return e.ctx
}

func (e *datagramAuthorizationEndpoint) LocalAddr() netip.AddrPort {
	return netip.AddrPort{}
}

func (e *datagramAuthorizationEndpoint) RemoteAddr() netip.AddrPort {
	return netip.AddrPort{}
}

func TestExternalDatagramRelayRejectsBeforeConnect(t *testing.T) {
	tests := []struct {
		name        string
		destination string
		idleTimeout time.Duration
		cancelled   bool
	}{
		{
			name:        "default deny",
			destination: "192.0.2.10:53",
			idleTimeout: time.Second,
		},
		{
			name:        "unspecified address",
			destination: "0.0.0.0:53",
			idleTimeout: time.Second,
		},
		{
			name:        "unsupported IPv6",
			destination: "[::1]:53",
			idleTimeout: time.Second,
		},
		{
			name:        "invalid port",
			destination: "192.0.2.10:0",
			idleTimeout: time.Second,
		},
		{
			name:        "invalid idle timeout",
			destination: "192.0.2.10:53",
			idleTimeout: 0,
		},
		{
			name:        "cancelled context",
			destination: "192.0.2.10:53",
			idleTimeout: time.Second,
			cancelled:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			if tc.cancelled {
				cancel()
			}

			guest := newDatagramAuthorizationEndpoint()
			defer testutil.CloseResource(t, guest)

			tr := &datagramAuthorizationTransport{
				err: errors.New("unexpected connection attempt"),
			}

			var p policy.Policy

			result, err := ServeDatagramRelay(
				ctx,
				guest,
				netip.MustParseAddrPort(tc.destination),
				p,
				tr,
				tc.idleTimeout,
			)

			if err == nil {
				t.Fatal("expected rejection")
			}

			if tc.cancelled && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected cancellation error: %v", err)
			}

			if tr.udpCalls != 0 || tr.tcpCalls != 0 {
				t.Fatal("rejected flow reached transport")
			}

			if result != (relay.DatagramResult{}) {
				t.Fatal("rejected flow recorded transfer statistics")
			}

			if guest.Context().Err() == nil {
				t.Fatal("guest endpoint was not closed")
			}
		})
	}
}

func TestExternalDatagramRelayProtocolIsolation(t *testing.T) {
	const authorized = "192.0.2.10:53"

	tests := []struct {
		name           string
		tcpDestination string
		udpDestination string
		destination    string
		wantConnect    bool
	}{
		{
			name:           "explicit UDP authorization",
			udpDestination: authorized,
			destination:    authorized,
			wantConnect:    true,
		},
		{
			name:           "TCP authorization does not authorize UDP",
			tcpDestination: authorized,
			destination:    authorized,
		},
		{
			name:           "different UDP destination address",
			udpDestination: authorized,
			destination:    "192.0.2.11:53",
		},
		{
			name:           "different UDP destination port",
			udpDestination: authorized,
			destination:    "192.0.2.10:54",
		},
		{
			name:           "independent TCP and UDP authorization",
			tcpDestination: "192.0.2.20:443",
			udpDestination: authorized,
			destination:    authorized,
			wantConnect:    true,
		},
		{
			name:           "TCP destination remains denied for UDP",
			tcpDestination: "192.0.2.20:443",
			udpDestination: authorized,
			destination:    "192.0.2.20:443",
		},
		{
			name:           "same destination explicitly authorized for both",
			tcpDestination: authorized,
			udpDestination: authorized,
			destination:    authorized,
			wantConnect:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := policy.NewWithUDP(
				tc.tcpDestination,
				tc.udpDestination,
			)
			if err != nil {
				t.Fatalf("create policy: %v", err)
			}

			guest := newDatagramAuthorizationEndpoint()
			defer testutil.CloseResource(t, guest)

			expected := errors.New("injected UDP transport failure")

			tr := &datagramAuthorizationTransport{
				err: expected,
			}

			destination := netip.MustParseAddrPort(tc.destination)

			result, err := ServeDatagramRelay(
				context.Background(),
				guest,
				destination,
				p,
				tr,
				time.Second,
			)

			if err == nil {
				t.Fatal("expected authorization or transport error")
			}

			if tc.wantConnect {
				if tr.udpCalls != 1 {
					t.Fatalf("expected one UDP connection, got %d",
						tr.udpCalls)
				}

				if tr.target != destination {
					t.Fatalf("unexpected transport destination: %s",
						tr.target)
				}

				if !errors.Is(err, expected) {
					t.Fatalf("transport error not propagated: %v", err)
				}
			} else {
				if tr.udpCalls != 0 {
					t.Fatal("unauthorized UDP connection attempted")
				}

				if errors.Is(err, expected) {
					t.Fatal("rejected flow reached transport")
				}
			}

			if tr.tcpCalls != 0 {
				t.Fatal("UDP relay attempted TCP connection")
			}

			if result != (relay.DatagramResult{}) {
				t.Fatal("failed flow recorded successful transfers")
			}

			if guest.Context().Err() == nil {
				t.Fatal("guest endpoint was not closed")
			}
		})
	}
}

func TestExternalDatagramRelayInvalidTransportResponse(t *testing.T) {
	const destination = "192.0.2.10:53"

	p, err := policy.NewWithUDP("", destination)
	if err != nil {
		t.Fatal(err)
	}

	guest := newDatagramAuthorizationEndpoint()
	defer testutil.CloseResource(t, guest)

	// Simulate a broken transport returning (nil, nil).
	tr := &datagramAuthorizationTransport{}

	result, err := ServeDatagramRelay(
		context.Background(),
		guest,
		netip.MustParseAddrPort(destination),
		p,
		tr,
		time.Second,
	)

	if err == nil {
		t.Fatal("nil transport connection was accepted")
	}

	if tr.udpCalls != 1 || tr.tcpCalls != 0 {
		t.Fatal("unexpected transport invocation")
	}

	if result != (relay.DatagramResult{}) {
		t.Fatal("invalid transport recorded successful transfers")
	}

	if guest.Context().Err() == nil {
		t.Fatal("guest endpoint was not closed")
	}
}
