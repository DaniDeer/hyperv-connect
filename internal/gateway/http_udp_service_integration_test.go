package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestInternalHTTPUDPServiceIsolation verifies that
// registered internal gateway services take precedence
// over external forwarding, regardless of external policy.
func TestInternalHTTPUDPServiceIsolation(t *testing.T) {
	testInternalHTTPUDPServiceIsolation(
		t,
		context.Background(),
		&securityProbeTransport{},
	)
}

func testInternalHTTPUDPServiceIsolation(
	t *testing.T,
	parent context.Context,
	provider *securityProbeTransport,
) {
	t.Helper()

	tests := []struct {
		name       string
		tcpAllowed string
		udpAllowed string
	}{
		{
			name: "default-deny",
		},
		{
			name:       "explicit-external-allow",
			tcpAllowed: "192.168.127.1:8080",
			udpAllowed: "192.168.127.1:9000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := policy.NewWithUDP(
				tt.tcpAllowed,
				tt.udpAllowed,
			)
			if err != nil {
				t.Fatal(err)
			}

			fixture := newTestRuntimeFixture(
				t, parent, p, provider,
			)

			clientStack := fixture.startEthernetClient(t)

			ctx := fixture.ctx
			deadline := fixture.deadline
			r := fixture.runtime

			gateway := tcpip.AddrFrom4(
				[4]byte{192, 168, 127, 1},
			)

			httpDestination := tcpip.FullAddress{
				NIC:  1,
				Addr: gateway,
				Port: 8080,
			}

			httpConn, err := gonet.DialContextTCP( //nolint:contextcheck // The fixture context derives from the test parent.
				ctx,
				clientStack,
				httpDestination,
				ipv4.ProtocolNumber,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.CloseResource(t, httpConn)

			if err := httpConn.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}

			transport := &http.Transport{
				DisableKeepAlives: true,
				DialContext: func(
					_ context.Context,
					network string,
					address string,
				) (net.Conn, error) {
					if network != "tcp" ||
						address != "192.168.127.1:8080" {
						return nil, errors.New(
							"unexpected HTTP test destination",
						)
					}

					return httpConn, nil
				},
			}
			defer transport.CloseIdleConnections()

			client := &http.Client{
				Transport: transport,
			}

			req, err := http.NewRequestWithContext( //nolint:contextcheck // Use the fixture-owned connection context.
				ctx,
				http.MethodGet,
				"http://192.168.127.1:8080/",
				nil,
			)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.CloseResource(t, resp.Body)

			body, err := io.ReadAll(
				io.LimitReader(resp.Body, 4096),
			)
			if err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode != http.StatusOK {
				t.Fatalf(
					"unexpected HTTP status: %d",
					resp.StatusCode,
				)
			}

			if string(body) != "PASS: native TCP networking\n" {
				t.Fatal("incorrect internal HTTP response")
			}

			_ = resp.Body.Close()
			_ = httpConn.Close()

			udpDestination := tcpip.FullAddress{
				NIC:  1,
				Addr: gateway,
				Port: 9000,
			}

			udpConn, err := gonet.DialUDP(
				clientStack,
				nil,
				&udpDestination,
				ipv4.ProtocolNumber,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.CloseResource(t, udpConn)

			if err := udpConn.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}

			payloads := [][]byte{
				{},
				[]byte("internal UDP echo"),
				bytes.Repeat([]byte{0xab}, 1024),
				bytes.Repeat([]byte{0x31}, 2048),
				bytes.Repeat([]byte{0x73}, 2049),
				bytes.Repeat([]byte{0x5c}, 4096),
				bytes.Repeat([]byte{0xa5}, 65507),
				{0x00, 0xff, 0x42},
			}

			buffer := make([]byte, 65535)

			for i, payload := range payloads {
				n, err := udpConn.Write(payload)
				if err != nil {
					t.Fatalf(
						"internal UDP datagram %d write: %v",
						i,
						err,
					)
				}

				if n != len(payload) {
					t.Fatal(io.ErrShortWrite)
				}

				n, err = udpConn.Read(buffer)
				if err != nil {
					t.Fatalf(
						"internal UDP datagram %d read: %v",
						i,
						err,
					)
				}

				if !bytes.Equal(buffer[:n], payload) {
					t.Fatalf(
						"internal UDP datagram %d mismatch",
						i,
					)
				}
			}

			_ = udpConn.Close()

			if attempts := provider.snapshot(); len(attempts) != 0 {
				t.Fatalf(
					"internal service reached external transport: %v",
					attempts,
				)
			}

			if active := r.lifecycle.Active(); active != 0 {
				t.Fatalf(
					"internal services created %d external handlers",
					active,
				)
			}

			fixture.quiesce()

			waitCtx, waitCancel := context.WithTimeout(
				context.WithoutCancel(parent),
				5*time.Second,
			)
			defer waitCancel()

			if err := r.lifecycle.Wait(waitCtx); err != nil {
				t.Fatal(err)
			}

			assertNoExternalForwardingActivity(t, waitCtx, r)

			if len(provider.snapshot()) != 0 {
				t.Fatal("unexpected external transport delegation")
			}

			t.Log("PASS: Internal HTTP service")
			t.Log("PASS: Internal UDP echo including empty datagrams")
			t.Log("PASS: Internal service precedence")
			t.Log("PASS: Zero external transport attempts")
			t.Log("PASS: Zero external forwarding activity")
		})
	}
}
