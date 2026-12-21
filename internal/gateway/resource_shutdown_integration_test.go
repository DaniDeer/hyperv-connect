package gateway

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/miekg/dns"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func TestIntegratedSaturatedResourceShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		t.Context(),
		20*time.Second,
	)
	defer cancel()

	limit := config.ResourceLimit(1)

	resources, err := (config.ResourceConfig{
		TCP: config.TCPResourceConfig{
			MaxActiveSessions: &limit,
			MaxInFlight:       &limit,
		},
		UDP: config.UDPResourceConfig{
			MaxActiveFlows: &limit,
		},
		HTTP: config.HTTPResourceConfig{
			MaxConnections: &limit,
		},
		DNS: config.DNSResourceConfig{
			MaxTCPConnections:    &limit,
			MaxUDPRequests:       &limit,
			MaxConcurrentLookups: &limit,
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	native := newForwardingHostFixture(t)

	fixture := newTestRuntimeFixtureWithResources(
		t,
		ctx,
		cancel,
		native.policy,
		native.provider,
		resources,
	)

	client := fixture.startEthernetClient(t)
	runtime := fixture.runtime

	deadline, _ := ctx.Deadline()

	dialTCP := func(address tcpip.FullAddress) *gonet.TCPConn {
		t.Helper()

		conn, err := gonet.DialContextTCP(
			ctx,
			client,
			address,
			ipv4.ProtocolNumber,
		)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			testutil.CloseResource(t, conn)
		})

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		return conn
	}

	external := tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4(native.destination.Addr().As4()),
		Port: native.destination.Port(),
	}

	// Occupy the configured external TCP session slot.
	tcpFlow := dialTCP(external)

	payload := []byte("combined resource shutdown")

	n, err := tcpFlow.Write(payload)
	if err != nil {
		t.Fatal(err)
	}

	if n != len(payload) {
		t.Fatal(io.ErrShortWrite)
	}

	response := make([]byte, len(payload))

	if _, err := io.ReadFull(tcpFlow, response); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(response, payload) {
		t.Fatal("TCP payload mismatch")
	}

	// Occupy the configured external UDP flow slot.
	udpFlow, err := gonet.DialUDP(
		client,
		nil,
		&external,
		ipv4.ProtocolNumber,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		testutil.CloseResource(t, udpFlow)
	})

	if err := udpFlow.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	n, err = udpFlow.Write(payload)
	if err != nil {
		t.Fatal(err)
	}

	if n != len(payload) {
		t.Fatal(io.ErrShortWrite)
	}

	udpResponse := make([]byte, 4096)

	n, err = udpFlow.Read(udpResponse)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(udpResponse[:n], payload) {
		t.Fatal("UDP payload mismatch")
	}

	waitForCapacityCondition(
		t,
		ctx,
		"active TCP and UDP forwarding",
		func() bool {
			return runtime.lifecycle.Active() == 2 &&
				capacityMetric(
					t, ctx, runtime,
					"hyperv_connect.flow.active",
					"tcp", "", "",
				) == 1 &&
				capacityMetric(
					t, ctx, runtime,
					"hyperv_connect.flow.active",
					"udp", "", "",
				) == 1
		},
	)

	t.Log("PASS: TCP and UDP forwarding capacities occupied")

	sendHTTP := func(conn net.Conn) {
		t.Helper()

		if _, err := io.WriteString(
			conn,
			"GET / HTTP/1.1\r\nHost: gateway.hyperv-connect.test\r\n\r\n",
		); err != nil {
			t.Fatal(err)
		}
	}

	// Occupy the only HTTP service connection.
	firstHTTP := dialTCP(virtualAddress(8080))

	sendHTTP(firstHTTP)

	httpResponse, err := http.ReadResponse(
		bufio.NewReader(firstHTTP),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	body, err := io.ReadAll(
		io.LimitReader(httpResponse.Body, 4096),
	)

	closeErr := httpResponse.Body.Close()

	if err != nil {
		t.Fatal(err)
	}

	if closeErr != nil {
		t.Fatal(closeErr)
	}

	if httpResponse.StatusCode != http.StatusOK ||
		string(body) != "PASS: native TCP networking\n" {
		t.Fatal("unexpected HTTP response")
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

	// Occupy the only DNS TCP service connection.
	firstDNS := &dns.Conn{
		Conn: dialTCP(virtualAddress(53)),
	}

	request := sendDNS(firstDNS)

	dnsResponse, err := firstDNS.ReadMsg()
	if err != nil {
		t.Fatal(err)
	}

	if dnsResponse.Id != request.Id ||
		!dnsResponse.Response ||
		dnsResponse.Rcode != dns.RcodeSuccess ||
		len(dnsResponse.Answer) != 1 {
		t.Fatal("unexpected DNS response")
	}

	record, ok := dnsResponse.Answer[0].(*dns.A)
	if !ok || !record.A.Equal(net.ParseIP(gatewayIP)) {
		t.Fatal("unexpected DNS record")
	}

	secondHTTP := dialTCP(virtualAddress(8080))

	secondDNS := &dns.Conn{
		Conn: dialTCP(virtualAddress(53)),
	}

	sendHTTP(secondHTTP)
	sendDNS(secondDNS)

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

		if n != 0 ||
			!errors.As(err, &netErr) ||
			!netErr.Timeout() {
			t.Fatalf(
				"expected saturated service: bytes=%d error=%v",
				n,
				err,
			)
		}

		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}

	assertWaiting(secondHTTP)
	assertWaiting(secondDNS.Conn)

	t.Log("PASS: HTTP and DNS TCP capacities saturated")

	if native.tcpProvider.attempts.Load() != 1 ||
		native.udpProvider.attempts.Load() != 1 {
		t.Fatal("unexpected native transport delegation")
	}

	if runtime.lifecycle.Context().Err() != nil ||
		ctx.Err() != nil {
		t.Fatal("runtime stopped before shutdown")
	}

	if runtime.lifecycle.Active() != 2 {
		t.Fatal("forwarding activity missing before shutdown")
	}

	telemetry := runtime.telemetry

	// No guest connection is closed before this call.
	if err := fixture.shutdown(); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Production runtime shutdown completed under saturation")

	if runtime.lifecycle.Context().Err() == nil {
		t.Fatal("runtime was not canceled")
	}

	if ctx.Err() != nil {
		t.Fatal("runtime shutdown canceled its parent")
	}

	if runtime.lifecycle.Active() != 0 {
		t.Fatal("remaining runtime handlers")
	}

	if runtime.telemetry != nil ||
		runtime.flowObserver != nil ||
		runtime.tcpAudit != nil ||
		runtime.udpAudit != nil ||
		len(runtime.auditRegistrations) != 0 {
		t.Fatal("remaining telemetry resources")
	}

	if _, err := telemetry.Collect(ctx); err == nil {
		t.Fatal("closed telemetry provider remained operational")
	}

	if native.tcpProvider.attempts.Load() != 1 ||
		native.udpProvider.attempts.Load() != 1 {
		t.Fatal("shutdown created additional native connections")
	}

	t.Log("PASS: All active forwarding handlers drained")
	t.Log("PASS: Runtime-owned internal service workers drained")
	t.Log("PASS: Telemetry resources released")
	t.Log("PASS: Parent context and transport provider ownership preserved")

	fixture.quiesce()
}
