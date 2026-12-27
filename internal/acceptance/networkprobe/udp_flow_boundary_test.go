package networkprobe

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
	"github.com/miekg/dns"
)

func TestUDPFlowProbeWaitCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()

	err := waitProbeDelay(ctx, time.Second)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait error = %v", err)
	}
}

func TestUDPFlowProbeWaitBoundaries(t *testing.T) {
	if err := waitProbeDelay(t.Context(), -time.Second); !errors.Is(
		err, errInvalidProbeSocket,
	) {
		t.Fatalf("negative delay error = %v", err)
	}

	if err := waitProbeDelay(t.Context(), 0); err != nil {
		t.Fatal(err)
	}

	if err := waitProbeDelay(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := waitProbeDelay(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled delay error = %v", err)
	}
}

type udpNativeFlowTestResult struct {
	counters receipt.Counters
	err      error
}

// serveUDPFlowTest independently observes the peer identity
// and actual DNS datagram lengths.
func serveUDPFlowTest(
	listener net.PacketConn,
	count int,
) (receipt.Counters, error) {
	var counters receipt.Counters
	var buffer [udpProbeMaxDatagramSize]byte
	var firstPeer string

	for range count {
		n, peer, err := listener.ReadFrom(buffer[:])
		if err != nil {
			return receipt.Counters{}, err
		}

		if firstPeer == "" {
			firstPeer = peer.String()
		}

		if peer.String() != firstPeer {
			return receipt.Counters{}, errors.New("UDP peer changed")
		}

		var request dns.Msg

		if err := request.Unpack(buffer[:n]); err != nil {
			return receipt.Counters{}, err
		}

		response := new(dns.Msg).SetReply(&request)
		response.Rcode = dns.RcodeNameError

		wire, err := response.Pack()
		if err != nil {
			return receipt.Counters{}, err
		}

		written, err := listener.WriteTo(wire, peer)
		if err != nil {
			return receipt.Counters{}, err
		}

		if written != len(wire) {
			return receipt.Counters{}, io.ErrShortWrite
		}

		counters.SentDatagrams++
		counters.ReceivedDatagrams++
		counters.SentBytes += int64(n)
		counters.ReceivedBytes += int64(written)
	}

	return counters, nil
}

func TestUDPFlowProbeNativeLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		idle  bool
		count int
	}{
		{name: "initial", idle: true, count: 4},
		{name: "recovered", idle: false, count: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener := newUDPProbeListener(t)

			target, err := netip.ParseAddrPort(
				listener.LocalAddr().String(),
			)
			if err != nil {
				t.Fatal(err)
			}

			source := netip.MustParseAddr("127.0.0.1")

			done := make(chan udpNativeFlowTestResult, 1)

			go func() {
				counters, err := serveUDPFlowTest(listener, tc.count)
				done <- udpNativeFlowTestResult{counters, err}
			}()

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			var counters receipt.Counters
			var waits int

			if tc.idle {
				counters, err = probeUDPFlowWith(
					ctx, source, target, 3, true,
					dialProbe,
					exchangeUDPDNS,
					func(ctx context.Context, delay time.Duration) error {
						waits++

						if delay != 65*time.Second {
							t.Errorf("idle delay = %v", delay)
						}

						return ctx.Err()
					},
				)
			} else {
				counters, err = probeUDPFlow(
					ctx, source, target, 3, false,
				)
			}

			if err != nil {
				t.Fatal(err)
			}

			observed := <-done

			if observed.err != nil {
				t.Fatal(observed.err)
			}

			if counters != observed.counters ||
				counters.SentDatagrams != int64(tc.count) {
				t.Fatalf("counters = %+v, observed = %+v",
					counters, observed.counters)
			}

			if tc.idle && waits != 1 {
				t.Fatalf("idle waits = %d", waits)
			}
		})
	}
}
