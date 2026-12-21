package gateway

import (
	"bytes"
	"context"
	"io"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestGatewayProtocolAuthorization validates independent
// TCP and UDP policies before native transport delegation.
func TestGatewayProtocolAuthorization(t *testing.T) {
	tests := []struct {
		name       string
		tcpAllowed string
		udpAllowed string
	}{
		{
			name:       "independent-protocol-rules",
			tcpAllowed: "198.51.100.10:9443",
			udpAllowed: "198.51.100.10:9444",
		},
		{
			name: "default-deny",
		},
	}

	destinations := []string{
		"198.51.100.10:9443",
		"198.51.100.10:9444",
		"198.51.100.10:9445",
		"198.51.100.11:9443",
		"198.51.100.11:9444",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				10*time.Second,
			)
			defer cancel()

			hostStack, hostEndpoint :=
				newTestIPv4Stack(
					t,
					[4]byte{192, 0, 2, 1},
				)

			if err := configureGateway(hostStack); err != nil {
				t.Fatal(err)
			}

			clientStack, clientEndpoint :=
				newTestIPv4Stack(
					t,
					[4]byte{192, 0, 2, 2},
				)

			clientStack.SetRouteTable([]tcpip.Route{
				{
					Destination: header.IPv4EmptySubnet,
					NIC:         1,
				},
			})

			var workers sync.WaitGroup

			workers.Add(2)

			go func() {
				defer workers.Done()
				transferTestPackets(
					ctx,
					clientEndpoint,
					hostEndpoint,
				)
			}()

			go func() {
				defer workers.Done()
				transferTestPackets(
					ctx,
					hostEndpoint,
					clientEndpoint,
				)
			}()

			runtime := lifecycle.New(ctx)
			local := observability.NewLocal(nil)

			defer func() {
				runtime.Stop()
				cancel()
				workers.Wait()

				cleanupCtx, cleanupCancel :=
					context.WithTimeout(
						context.Background(),
						5*time.Second,
					)
				defer cleanupCancel()

				if err := runtime.Wait(cleanupCtx); err != nil {
					t.Errorf("runtime cleanup: %v", err)
					return
				}

				if err := local.Shutdown(cleanupCtx); err != nil {
					t.Errorf("telemetry cleanup: %v", err)
				}
			}()

			p, err := policy.NewWithUDP(
				tt.tcpAllowed,
				tt.udpAllowed,
			)
			if err != nil {
				t.Fatal(err)
			}

			provider := &securityProbeTransport{}

			observer, err :=
				observability.NewFlowObserver(
					local.Telemetry(),
				)
			if err != nil {
				t.Fatal(err)
			}

			tcpLogger, err := newForwarderAuditLogger(
				local.Telemetry(),
				observability.ProtocolTCP,
			)
			if err != nil {
				t.Fatal(err)
			}

			udpLogger, err := newForwarderAuditLogger(
				local.Telemetry(),
				observability.ProtocolUDP,
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := registerTCPHandler(
				hostStack,
				runtime,
				p,
				ForwardingExternalTest,
				provider,
				observer,
				tcpLogger,
				config.ResourceSettings{},
			); err != nil {
				t.Fatal(err)
			}

			if err := registerUDPHandler(
				hostStack,
				runtime,
				p,
				ForwardingExternalTest,
				provider,
				observer,
				udpLogger,
				config.ResourceSettings{},
			); err != nil {
				t.Fatal(err)
			}

			metricValue := func(
				name string,
				protocol string,
				attribute string,
				value string,
			) int64 {
				t.Helper()

				data, err := local.Collect(ctx)
				if err != nil {
					t.Fatal(err)
				}

				snapshot, err :=
					observability.BuildDiagnosticSnapshot(
						data,
						time.Now(),
					)
				if err != nil {
					t.Fatal(err)
				}

				var result int64

				for _, point := range snapshot.Metrics {
					if point.Name != name ||
						point.Attributes["protocol"] != protocol ||
						point.Value == nil {
						continue
					}

					if attribute != "" &&
						point.Attributes[attribute] != value {
						continue
					}

					result += *point.Value
				}

				return result
			}

			waitForMetric := func(
				name string,
				protocol string,
				attribute string,
				value string,
				expected int64,
			) {
				t.Helper()

				ticker := time.NewTicker(time.Millisecond)
				defer ticker.Stop()

				for {
					actual := metricValue(
						name,
						protocol,
						attribute,
						value,
					)

					if actual == expected {
						return
					}

					if actual > expected {
						t.Fatalf(
							"%s/%s: got %d, want %d",
							name,
							protocol,
							actual,
							expected,
						)
					}

					select {
					case <-ctx.Done():
						t.Fatalf(
							"metric timeout: %s/%s",
							name,
							protocol,
						)

					case <-ticker.C:
					}
				}
			}

			requests := map[string]int64{}
			rejections := map[string]int64{}
			completed := map[string]int64{}

			var expectedAttempts int

			for _, destination := range destinations {
				address := netip.MustParseAddrPort(
					destination,
				)

				target := tcpip.FullAddress{
					NIC:  1,
					Addr: tcpip.AddrFrom4(address.Addr().As4()),
					Port: address.Port(),
				}

				for _, protocol := range []string{
					"tcp",
					"udp",
				} {
					allowed := (protocol == "tcp" &&
						destination == tt.tcpAllowed) ||
						(protocol == "udp" &&
							destination == tt.udpAllowed)

					switch protocol {
					case "tcp":
						conn, err := gonet.DialContextTCP(
							ctx,
							clientStack,
							target,
							ipv4.ProtocolNumber,
						)

						if conn != nil {
							_ = conn.Close()
						}

						if !allowed && err == nil {
							t.Fatalf(
								"unauthorized TCP connection: %s",
								destination,
							)
						}

					case "udp":
						conn, err := gonet.DialUDP(
							clientStack,
							nil,
							&target,
							ipv4.ProtocolNumber,
						)
						if err != nil {
							t.Fatal(err)
						}

						deadline, _ := ctx.Deadline()

						if err := conn.SetDeadline(deadline); err != nil {
							_ = conn.Close()
							t.Fatal(err)
						}

						_, err = conn.Write(
							[]byte("authorization probe"),
						)

						_ = conn.Close()

						if err != nil {
							t.Fatal(err)
						}
					}

					requests[protocol]++

					waitForMetric(
						"hyperv_connect.flow.requests",
						protocol,
						"",
						"",
						requests[protocol],
					)

					if allowed {
						expectedAttempts++
						completed[protocol]++

						waitForMetric(
							"hyperv_connect.flow.completed",
							protocol,
							"outcome",
							"connect_error",
							completed[protocol],
						)
					} else {
						rejections[protocol]++

						waitForMetric(
							"hyperv_connect.flow.rejections",
							protocol,
							"reason",
							"policy",
							rejections[protocol],
						)
					}

					attempts := provider.snapshot()

					if len(attempts) != expectedAttempts {
						t.Fatalf(
							"%s/%s: got %d native attempts, want %d",
							protocol,
							destination,
							len(attempts),
							expectedAttempts,
						)
					}

					if allowed {
						last := attempts[len(attempts)-1]

						if last.protocol != protocol ||
							last.destination != address {
							t.Fatal("incorrect native delegation")
						}
					}
				}
			}

			runtime.Stop()

			waitCtx, waitCancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer waitCancel()

			if err := runtime.Wait(waitCtx); err != nil {
				t.Fatal(err)
			}

			if runtime.Active() != 0 {
				t.Fatal("security probe handlers remained active")
			}

			for _, protocol := range []string{"tcp", "udp"} {
				if active := metricValue(
					"hyperv_connect.flow.active",
					protocol,
					"",
					"",
				); active != 0 {
					t.Fatalf(
						"remaining active %s flows: %d",
						protocol,
						active,
					)
				}
			}

			t.Logf(
				"PASS: %d native attempts, %d policy rejections",
				expectedAttempts,
				rejections["tcp"]+rejections["udp"],
			)
		})
	}
}

// TestGatewayForwardingModeEnforcement verifies that an
// explicitly allowed destination cannot activate external
// forwarding outside the configured external mode.
func TestGatewayForwardingModeEnforcement(t *testing.T) {
	tests := []struct {
		name          string
		mode          ForwardingMode
		withTransport bool
		localTCP      bool
		external      bool
	}{
		{
			name:          "audit-only",
			mode:          ForwardingAuditOnly,
			withTransport: true,
		},
		{
			name:          "local-echo",
			mode:          ForwardingLocalEcho,
			withTransport: true,
			localTCP:      true,
		},
		{
			name:          "local-relay",
			mode:          ForwardingLocalRelay,
			withTransport: true,
			localTCP:      true,
		},
		{
			name:          "unknown-mode",
			mode:          ForwardingMode(255),
			withTransport: true,
		},
		{
			name: "external-without-transport",
			mode: ForwardingExternalTest,
		},
		{
			name:          "external-with-transport",
			mode:          ForwardingExternalTest,
			withTransport: true,
			external:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				10*time.Second,
			)
			defer cancel()

			hostStack, hostEndpoint :=
				newTestIPv4Stack(
					t,
					[4]byte{192, 0, 2, 1},
				)

			if err := configureGateway(hostStack); err != nil {
				t.Fatal(err)
			}

			clientStack, clientEndpoint :=
				newTestIPv4Stack(
					t,
					[4]byte{192, 0, 2, 2},
				)

			clientStack.SetRouteTable([]tcpip.Route{
				{
					Destination: header.IPv4EmptySubnet,
					NIC:         1,
				},
			})

			var workers sync.WaitGroup

			workers.Add(2)

			go func() {
				defer workers.Done()
				transferTestPackets(
					ctx,
					clientEndpoint,
					hostEndpoint,
				)
			}()

			go func() {
				defer workers.Done()
				transferTestPackets(
					ctx,
					hostEndpoint,
					clientEndpoint,
				)
			}()

			runtime := lifecycle.New(ctx)
			local := observability.NewLocal(nil)

			defer func() {
				runtime.Stop()
				cancel()
				workers.Wait()

				cleanupCtx, cleanupCancel :=
					context.WithTimeout(
						context.Background(),
						5*time.Second,
					)
				defer cleanupCancel()

				if err := runtime.Wait(cleanupCtx); err != nil {
					t.Errorf("runtime cleanup: %v", err)
					return
				}

				if err := local.Shutdown(cleanupCtx); err != nil {
					t.Errorf("telemetry cleanup: %v", err)
				}
			}()

			destination := netip.MustParseAddrPort(
				"192.168.127.1:9443",
			)

			p, err := policy.NewWithTCPAndUDP(
				destination.String(),
			)
			if err != nil {
				t.Fatal(err)
			}

			if !p.AllowsTCP(destination) ||
				!p.AllowsUDP(destination) {
				t.Fatal("test policy must allow both protocols")
			}

			probe := &securityProbeTransport{}

			var provider transport.Transport

			if tt.withTransport {
				provider = probe
			}

			observer, err :=
				observability.NewFlowObserver(
					local.Telemetry(),
				)
			if err != nil {
				t.Fatal(err)
			}

			tcpLogger, err := newForwarderAuditLogger(
				local.Telemetry(),
				observability.ProtocolTCP,
			)
			if err != nil {
				t.Fatal(err)
			}

			udpLogger, err := newForwarderAuditLogger(
				local.Telemetry(),
				observability.ProtocolUDP,
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := registerTCPHandler(
				hostStack,
				runtime,
				p,
				tt.mode,
				provider,
				observer,
				tcpLogger,
				config.ResourceSettings{},
			); err != nil {
				t.Fatal(err)
			}

			if err := registerUDPHandler(
				hostStack,
				runtime,
				p,
				tt.mode,
				provider,
				observer,
				udpLogger,
				config.ResourceSettings{},
			); err != nil {
				t.Fatal(err)
			}

			target := tcpip.FullAddress{
				NIC:  1,
				Addr: tcpip.AddrFrom4(destination.Addr().As4()),
				Port: destination.Port(),
			}

			deadline, _ := ctx.Deadline()

			tcpConn, err := gonet.DialContextTCP(
				ctx,
				clientStack,
				target,
				ipv4.ProtocolNumber,
			)

			if tcpConn != nil {
				defer testutil.CloseResource(t, tcpConn)
			}

			if tt.localTCP {
				if err != nil {
					t.Fatal(err)
				}

				if err := tcpConn.SetDeadline(deadline); err != nil {
					t.Fatal(err)
				}

				payload := []byte("isolated local TCP test")

				n, err := tcpConn.Write(payload)
				if err != nil {
					t.Fatal(err)
				}

				if n != len(payload) {
					t.Fatal(io.ErrShortWrite)
				}

				if err := tcpConn.CloseWrite(); err != nil {
					t.Fatal(err)
				}

				response, err := io.ReadAll(
					io.LimitReader(tcpConn, 4096),
				)
				if err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(response, payload) {
					t.Fatal("incorrect local TCP response")
				}
			} else if !tt.external && err == nil {
				t.Fatal("TCP mode rejection expected")
			}

			udpConn, err := gonet.DialUDP(
				clientStack,
				nil,
				&target,
				ipv4.ProtocolNumber,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.CloseResource(t, udpConn)

			if err := udpConn.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}

			if _, err := udpConn.Write(
				[]byte("UDP mode enforcement probe"),
			); err != nil {
				t.Fatal(err)
			}

			expectedMetrics := make(map[string]int64)

			expectedMetrics["tcp/flow.requests"] = 1
			expectedMetrics["udp/flow.requests"] = 1

			switch {
			case tt.external:
				expectedMetrics["tcp/flow.completed/connect_error"] = 1
				expectedMetrics["udp/flow.completed/connect_error"] = 1

			case tt.localTCP:
				expectedMetrics["tcp/flow.completed/success"] = 1
				expectedMetrics["udp/flow.rejections/mode"] = 1

			default:
				expectedMetrics["tcp/flow.rejections/mode"] = 1
				expectedMetrics["udp/flow.rejections/mode"] = 1
			}

			collect := func() map[string]int64 {
				t.Helper()

				data, err := local.Collect(ctx)
				if err != nil {
					t.Fatal(err)
				}

				snapshot, err :=
					observability.BuildDiagnosticSnapshot(
						data,
						time.Now(),
					)
				if err != nil {
					t.Fatal(err)
				}

				values := make(map[string]int64)

				for _, point := range snapshot.Metrics {
					if point.Value == nil {
						continue
					}

					const prefix = "hyperv_connect."

					key := point.Attributes["protocol"] +
						"/" + point.Name[len(prefix):]

					switch point.Name {
					case "hyperv_connect.flow.rejections":
						key += "/" + point.Attributes["reason"]

					case "hyperv_connect.flow.completed":
						key += "/" + point.Attributes["outcome"]

					case "hyperv_connect.flow.bytes",
						"hyperv_connect.flow.datagrams":
						key += "/" + point.Attributes["direction"]
					}

					values[key] += *point.Value
				}

				return values
			}

			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()

			for {
				values := collect()
				complete := true

				for key, expected := range expectedMetrics {
					if values[key] > expected {
						t.Fatalf(
							"%s: got %d, want %d",
							key,
							values[key],
							expected,
						)
					}

					if values[key] != expected {
						complete = false
					}
				}

				if complete {
					break
				}

				select {
				case <-ctx.Done():
					t.Fatalf(
						"mode accounting incomplete: %v",
						values,
					)

				case <-ticker.C:
				}
			}

			runtime.Stop()

			waitCtx, waitCancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer waitCancel()

			if err := runtime.Wait(waitCtx); err != nil {
				t.Fatal(err)
			}

			if runtime.Active() != 0 {
				t.Fatal("mode test left active handlers")
			}

			attempts := probe.snapshot()

			if tt.external {
				if len(attempts) != 2 {
					t.Fatalf(
						"expected two external attempts, got %d",
						len(attempts),
					)
				}

				protocols := make(map[string]int)

				for _, attempt := range attempts {
					if attempt.destination != destination {
						t.Fatal("unexpected delegated destination")
					}

					protocols[attempt.protocol]++
				}

				if protocols["tcp"] != 1 ||
					protocols["udp"] != 1 {
					t.Fatal("incorrect protocol delegation")
				}
			} else if len(attempts) != 0 {
				t.Fatal("external transport reached outside external mode")
			}

			values := collect()

			for key, expected := range expectedMetrics {
				if values[key] != expected {
					t.Fatalf(
						"final metric %s: got %d, want %d",
						key,
						values[key],
						expected,
					)
				}
			}

			for _, protocol := range []string{"tcp", "udp"} {
				if values[protocol+"/flow.active"] != 0 {
					t.Fatal("remaining active flow")
				}

				var terminal int64

				for _, suffix := range []string{
					"flow.completed/success",
					"flow.completed/cancelled",
					"flow.completed/connect_error",
					"flow.completed/relay_error",
					"flow.completed/idle_timeout",
					"flow.completed/unknown",
					"flow.rejections/policy",
					"flow.rejections/mode",
					"flow.rejections/capacity",
					"flow.rejections/shutdown",
					"flow.rejections/endpoint",
					"flow.rejections/invalid_destination",
					"flow.rejections/unknown",
				} {
					terminal += values[protocol+"/"+suffix]
				}

				if terminal != 1 {
					t.Fatalf(
						"incorrect %s terminal accounting: %d",
						protocol,
						terminal,
					)
				}
			}

			t.Logf(
				"PASS: %s, external attempts=%d, active handlers=0",
				tt.name,
				len(attempts),
			)
		})
	}
}
