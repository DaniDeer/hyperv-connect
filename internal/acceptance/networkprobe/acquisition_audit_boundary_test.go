package networkprobe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
)

func TestAcceptanceAuditBoundaryHeldFlowMissingSocket(t *testing.T) {
	for _, stage := range []string{"tcp", "udp"} {
		t.Run(stage, func(t *testing.T) {
			f := newHeldFlowTestFixture(t)

			acquireTCP := f.acquireTCP
			acquireUDP := f.acquireUDP

			want := []string{"acquire_tcp"}
			wantTCPClosed := 0

			if stage == "tcp" {
				acquireTCP = func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
					f.calls = append(f.calls, "acquire_tcp")
					return nil, nil
				}
			} else {
				acquireUDP = func(context.Context, netip.Addr, netip.AddrPort) (net.Conn, error) {
					f.calls = append(f.calls, "acquire_udp")
					return nil, nil
				}

				want = append(want, "acquire_udp", "close_tcp")
				wantTCPClosed = 1
			}

			flow, err := openHeldNetworkFlowWith(
				t.Context(), f.source, f.tcpTarget, f.udpTarget,
				3, acquireTCP, acquireUDP, f.exchange,
			)

			if flow != nil ||
				!errors.Is(err, errInvalidProbeSocket) ||
				f.tcp.closed != wantTCPClosed ||
				f.udp.closed != 0 ||
				!slices.Equal(f.calls, want) {
				t.Fatalf("missing socket accepted: calls=%v err=%v", f.calls, err)
			}
		})
	}
}

func TestAcceptanceAuditBoundaryExternalCapacityMissingUDP(t *testing.T) {
	f := newExternalCapacityLifecycleFixture(t)
	operations := f.operations()

	operations.acquireUDP = func(
		context.Context, netip.Addr, netip.AddrPort,
	) (net.Conn, error) {
		return nil, nil
	}

	err := runExternalCapacityWith(
		t.Context(), f.source, f.tcpTargets, f.udpTarget, 3, operations,
	)

	if !errors.Is(err, errInvalidProbeSocket) ||
		f.tcp.closed != 1 ||
		f.udp.closed != 0 {
		t.Fatalf("missing capacity UDP socket accepted: %v", err)
	}
}
