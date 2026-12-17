package gateway

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/miekg/dns"

	"github.com/DaniDeer/hyperv-connect/internal/dnsproxy"

	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// TestInternalDNSServiceIsolation validates the local DNS
// service over TCP and UDP without external resolution
// or native transport delegation.
func TestInternalDNSServiceIsolation(t *testing.T) {
	testInternalDNSServiceIsolation(
		t,
		context.Background(),
		&securityProbeTransport{},
	)
}

func testInternalDNSServiceIsolation(
	t *testing.T,
	parent context.Context,
	provider *securityProbeTransport,
) {
	t.Helper()

	tests := []struct {
		name        string
		destination string
	}{
		{
			name: "default-deny",
		},
		{
			name:        "explicit-external-allow",
			destination: "192.168.127.1:53",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { //nolint:contextcheck // Each subtest owns a runtime fixture derived from the parent context.
			p, err := policy.NewWithTCPAndUDP(
				tt.destination,
			)
			if err != nil {
				t.Fatal(err)
			}

			if p.DNSResolver() != policy.DNSResolverDisabled {
				t.Fatal("external DNS resolution must be disabled")
			}

			fixture := newTestRuntimeFixture(
				t, parent, p, provider,
			)

			r := fixture.runtime

			if r.dnsResolver != nil {
				t.Fatal("unexpected native DNS resolver")
			}

			clientStack := fixture.startEthernetClient(t)
			ctx := fixture.ctx
			deadline := fixture.deadline

			destination := tcpip.FullAddress{
				NIC: 1,
				Addr: tcpip.AddrFrom4(
					[4]byte{192, 168, 127, 1},
				),
				Port: 53,
			}

			queries := []struct {
				name          string
				qname         string
				qtype         uint16
				qclass        uint16
				rcode         int
				authoritative bool
				address       bool
			}{
				{
					name:          "local-a",
					qname:         dnsName,
					qtype:         dns.TypeA,
					qclass:        dns.ClassINET,
					rcode:         dns.RcodeSuccess,
					authoritative: true,
					address:       true,
				},
				{
					name:          "local-aaaa",
					qname:         dnsName,
					qtype:         dns.TypeAAAA,
					qclass:        dns.ClassINET,
					rcode:         dns.RcodeSuccess,
					authoritative: true,
				},
				{
					name:          "local-mixed-case",
					qname:         "Gateway.HyperV-Connect.Test.",
					qtype:         dns.TypeA,
					qclass:        dns.ClassINET,
					rcode:         dns.RcodeSuccess,
					authoritative: true,
					address:       true,
				},
				{
					name:   "external-a-disabled",
					qname:  "external.example.test.",
					qtype:  dns.TypeA,
					qclass: dns.ClassINET,
					rcode:  dns.RcodeRefused,
				},
				{
					name:   "external-aaaa-disabled",
					qname:  "external.example.test.",
					qtype:  dns.TypeAAAA,
					qclass: dns.ClassINET,
					rcode:  dns.RcodeRefused,
				},
				{
					name:   "unsupported-class",
					qname:  dnsName,
					qtype:  dns.TypeA,
					qclass: dns.ClassCHAOS,
					rcode:  dns.RcodeRefused,
				},
			}

			for _, protocol := range []string{
				"udp",
				"tcp",
			} {
				for _, query := range queries {
					t.Run(
						protocol+"/"+query.name,
						func(t *testing.T) {
							var conn net.Conn
							var err error

							switch protocol {
							case "udp":
								conn, err = gonet.DialUDP(
									clientStack,
									nil,
									&destination,
									ipv4.ProtocolNumber,
								)

							case "tcp":
								conn, err = gonet.DialContextTCP(
									ctx,
									clientStack,
									destination,
									ipv4.ProtocolNumber,
								)
							}

							if err != nil {
								t.Fatal(err)
							}
							defer testutil.CloseResource(t, conn)

							if err := conn.SetDeadline(deadline); err != nil {
								t.Fatal(err)
							}

							req := new(dns.Msg)

							req.SetQuestion(
								query.qname,
								query.qtype,
							)

							req.Question[0].Qclass = query.qclass
							req.RecursionDesired = true

							dnsConn := &dns.Conn{
								Conn: conn,
							}

							client := &dns.Client{
								Net:     protocol,
								Timeout: 3 * time.Second,
							}

							response, _, err :=
								client.ExchangeWithConnContext(
									ctx,
									req,
									dnsConn,
								)
							if err != nil {
								t.Fatal(err)
							}

							if response.Id != req.Id ||
								!response.Response {
								t.Fatal("invalid DNS response identity")
							}

							if response.Rcode != query.rcode {
								t.Fatalf(
									"DNS response code: got %d, want %d",
									response.Rcode,
									query.rcode,
								)
							}

							if response.Authoritative != query.authoritative {
								t.Fatal("incorrect authoritative flag")
							}

							if response.RecursionAvailable {
								t.Fatal("unexpected DNS recursion availability")
							}

							if response.Truncated {
								t.Fatal("unexpected truncated DNS response")
							}

							if !query.address {
								if len(response.Answer) != 0 {
									t.Fatal("unexpected DNS answer records")
								}

								return
							}

							if len(response.Answer) != 1 {
								t.Fatal("expected exactly one DNS address record")
							}

							record, ok :=
								response.Answer[0].(*dns.A)

							if !ok {
								t.Fatal("incorrect DNS record type")
							}

							if !record.A.Equal(
								net.ParseIP(gatewayIP),
							) {
								t.Fatal("incorrect gateway DNS address")
							}

							if record.Hdr.Ttl != dnsproxy.LocalTTL {
								t.Fatal("incorrect local DNS TTL")
							}

							if dns.CanonicalName(record.Hdr.Name) !=
								dns.CanonicalName(query.qname) {
								t.Fatal("incorrect DNS record name")
							}
						},
					)
				}
			}

			if len(provider.snapshot()) != 0 {
				t.Fatal("local DNS reached external transport")
			}

			if r.lifecycle.Active() != 0 {
				t.Fatal("local DNS created external handlers")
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
				t.Fatal("unexpected native DNS delegation")
			}

			t.Log("PASS: Local DNS over TCP and UDP")
			t.Log("PASS: External resolution disabled")
			t.Log("PASS: Internal DNS service precedence")
			t.Log("PASS: Zero external forwarding activity")
		})
	}
}
