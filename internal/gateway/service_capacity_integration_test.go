package gateway

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/policy"

	"github.com/miekg/dns"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestIntegratedServiceTCPConnectionCapacity(t *testing.T) {
	limit := config.ResourceLimit(1)

	resources, err := (config.ResourceConfig{
		HTTP: config.HTTPResourceConfig{
			MaxConnections: &limit,
		},
		DNS: config.DNSResourceConfig{
			MaxTCPConnections: &limit,
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	p, err := policy.NewWithUDP("", "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	provider := &securityProbeTransport{}

	fixture := newTestRuntimeFixtureWithResources(
		t, ctx, cancel, p, provider, resources,
	)

	clientStack := fixture.startEthernetClient(t)

	deadline, _ := ctx.Deadline()

	dial := func(port uint16) net.Conn {
		t.Helper()

		conn, err := gonet.DialContextTCP(
			ctx,
			clientStack,
			tcpip.FullAddress{
				NIC: 1,
				Addr: tcpip.AddrFrom4(
					[4]byte{192, 168, 127, 1},
				),
				Port: port,
			},
			ipv4.ProtocolNumber,
		)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = conn.Close()
		})

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		return conn
	}

	sendHTTP := func(conn net.Conn) {
		t.Helper()

		if _, err := io.WriteString(
			conn,
			"GET / HTTP/1.1\r\nHost: gateway.hyperv-connect.test\r\n\r\n",
		); err != nil {
			t.Fatal(err)
		}
	}

	readHTTP := func(reader *bufio.Reader) {
		t.Helper()

		response, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
		closeErr := response.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		if closeErr != nil {
			t.Fatal(closeErr)
		}

		if response.StatusCode != http.StatusOK ||
			string(body) != "PASS: native TCP networking\n" {
			t.Fatal("unexpected HTTP response")
		}
	}

	sendDNS := func(conn *dns.Conn) *dns.Msg {
		t.Helper()

		request := new(dns.Msg)
		request.SetQuestion(dnsName, dns.TypeA)

		if err := conn.WriteMsg(request); err != nil {
			t.Fatal(err)
		}

		return request
	}

	readDNS := func(conn *dns.Conn, request *dns.Msg) {
		t.Helper()

		response, err := conn.ReadMsg()
		if err != nil {
			t.Fatal(err)
		}

		if response.Id != request.Id ||
			!response.Response ||
			response.Rcode != dns.RcodeSuccess ||
			len(response.Answer) != 1 {
			t.Fatal("unexpected DNS response")
		}

		address, ok := response.Answer[0].(*dns.A)

		if !ok || !address.A.Equal(net.ParseIP(gatewayIP)) {
			t.Fatal("unexpected DNS address")
		}
	}

	assertWaiting := func(conn net.Conn) {
		t.Helper()

		if err := conn.SetReadDeadline(
			time.Now().Add(200 * time.Millisecond),
		); err != nil {
			t.Fatal(err)
		}

		var probe [1]byte

		n, err := conn.Read(probe[:])

		var netErr net.Error

		if n != 0 || !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected capacity wait: bytes=%d error=%v", n, err)
		}

		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	firstHTTP := dial(8080)
	firstHTTPReader := bufio.NewReader(firstHTTP)

	sendHTTP(firstHTTP)
	readHTTP(firstHTTPReader)

	firstDNS := &dns.Conn{Conn: dial(53)}
	readDNS(firstDNS, sendDNS(firstDNS))

	t.Log("PASS: Independent HTTP and DNS connection capacity")

	secondHTTP := dial(8080)
	secondDNS := &dns.Conn{Conn: dial(53)}

	sendHTTP(secondHTTP)
	secondRequest := sendDNS(secondDNS)

	assertWaiting(secondHTTP)
	assertWaiting(secondDNS.Conn)

	t.Log("PASS: HTTP and DNS requests wait at configured capacity")

	// Existing connections must remain usable while saturated.
	sendHTTP(firstHTTP)
	readHTTP(firstHTTPReader)
	readDNS(firstDNS, sendDNS(firstDNS))

	t.Log("PASS: Existing service connections remain operational")

	if err := firstHTTP.Close(); err != nil {
		t.Fatal(err)
	}

	readHTTP(bufio.NewReader(secondHTTP))

	t.Log("PASS: HTTP processing resumes after slot release")

	if err := firstDNS.Close(); err != nil {
		t.Fatal(err)
	}

	readDNS(secondDNS, secondRequest)

	t.Log("PASS: DNS TCP processing resumes after slot release")

	if len(provider.snapshot()) != 0 {
		t.Fatal("internal services reached external transport")
	}

	if fixture.runtime.lifecycle.Context().Err() != nil {
		t.Fatal("service saturation stopped the runtime")
	}

	t.Log("PASS: Resource saturation preserves service isolation")
}
