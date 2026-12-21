package gateway

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

func waitForCapacityCondition(
	t *testing.T,
	ctx context.Context,
	description string,
	condition func() bool,
) {
	t.Helper()

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		if condition() {
			return
		}

		select {
		case <-ctx.Done():
			t.Fatalf("timeout waiting for %s", description)

		case <-ticker.C:
		}
	}
}

// TestIntegratedForwardingCapacity validates the production
// TCP and UDP limits, independent protocol admission,
// TCP capacity recovery, and complete runtime drain.
func TestIntegratedForwardingCapacity(t *testing.T) {
	testIntegratedForwardingLifecycle(
		t, context.Background(), false,
		newForwardingHostFixture(t), config.ResourceSettings{},
	)
}

func TestIntegratedForwardingShutdown(t *testing.T) {
	testIntegratedForwardingLifecycle(
		t, context.Background(), true,
		newForwardingHostFixture(t), config.ResourceSettings{},
	)
}

func testIntegratedForwardingLifecycle(
	t *testing.T,
	parent context.Context,
	directShutdown bool,
	fixture *forwardingHostFixture,
	resources config.ResourceSettings,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		parent,
		15*time.Second,
	)
	defer cancel()

	tcpLimit := resources.TCPMaxActiveSessions()
	udpLimit := resources.UDPMaxActiveFlows()

	destination := fixture.destination
	p := fixture.policy
	provider := fixture.provider
	tcpProvider := fixture.tcpProvider
	udpProvider := fixture.udpProvider

	initialTCPAttempts := tcpProvider.attempts.Load()
	initialUDPAttempts := udpProvider.attempts.Load()

	guest, host := net.Pipe()

	var workers sync.WaitGroup

	var settings config.TelemetrySettings
	var sink bytes.Buffer

	logger := testutil.NewEnabledDiscardLogger()

	if directShutdown {
		var err error

		settings, err = (config.TelemetryConfig{
			Metrics: config.MetricsConfig{
				Output:     config.MetricOutputLocal,
				OnShutdown: true,
			},
		}).Compile()
		if err != nil {
			t.Fatal(err)
		}

		logger = slog.New(
			slog.NewJSONHandler(&sink, nil),
		)
	}

	r, initErr := NewRuntime(
		ctx,
		p,
		ForwardingExternalTest,
		provider,
		settings,
		logger,
		resources,
	)

	shutdownComplete := false

	defer func() { //nolint:contextcheck // Cleanup must survive test context cancellation.
		cancel()

		_ = guest.Close()
		_ = host.Close()

		workers.Wait()

		if r != nil && !shutdownComplete {
			if err := r.Shutdown(host); err != nil {
				t.Errorf("runtime shutdown: %v", err)
			}

			if r.lifecycle.Active() != 0 {
				t.Error("remaining runtime handlers")
			}
		}
	}()

	if initErr != nil {
		t.Fatal(initErr)
	}

	deadline, _ := ctx.Deadline()

	if err := guest.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := host.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	clientStack, clientEndpoint :=
		newTestEthernetClient(t)

	workers.Add(1)

	go func() {
		defer workers.Done()

		if err := r.Serve(host); err != nil && //nolint:contextcheck // Runtime owns the transport context.
			ctx.Err() == nil &&
			r.lifecycle.Context().Err() == nil {
			t.Errorf("runtime transport: %v", err)
		}
	}()

	request := "POST /connect HTTP/1.1\r\n" +
		"Host: hyperv-connect\r\n" +
		"Content-Length: 0\r\n\r\n"

	if _, err := io.WriteString(
		guest,
		request,
	); err != nil {
		t.Fatal(err)
	}

	workers.Add(2)

	go func() {
		defer workers.Done()

		if err := sendTestEthernetPackets(
			ctx,
			clientEndpoint,
			guest,
		); err != nil && ctx.Err() == nil &&
			r.lifecycle.Context().Err() == nil {
			t.Errorf("guest transmit: %v", err)
		}
	}()

	go func() {
		defer workers.Done()

		if err := receiveTestEthernetPackets(
			ctx,
			guest,
			clientEndpoint,
		); err != nil && ctx.Err() == nil &&
			r.lifecycle.Context().Err() == nil {
			t.Errorf("guest receive: %v", err)
		}
	}()

	address := tcpip.FullAddress{
		NIC: 1,
		Addr: tcpip.AddrFrom4(
			destination.Addr().As4(),
		),
		Port: destination.Port(),
	}

	var tcpConnections []*gonet.TCPConn
	var udpConnections []*gonet.UDPConn

	defer func() {
		for _, conn := range tcpConnections {
			_ = conn.Close()
		}

		for _, conn := range udpConnections {
			_ = conn.Close()
		}
	}()

	verifyTCP := func(conn *gonet.TCPConn) {
		t.Helper()

		payload := []byte("capacity TCP verification")

		n, err := conn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		response := make([]byte, len(payload))

		if _, err := io.ReadFull(
			conn,
			response,
		); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(response, payload) {
			t.Fatal("TCP capacity payload mismatch")
		}
	}

	verifyUDP := func(conn *gonet.UDPConn) {
		t.Helper()

		payload := []byte("capacity UDP verification")

		n, err := conn.Write(payload)
		if err != nil {
			t.Fatal(err)
		}

		if n != len(payload) {
			t.Fatal(io.ErrShortWrite)
		}

		response := make([]byte, 4096)

		n, err = conn.Read(response)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(response[:n], payload) {
			t.Fatal("UDP capacity payload mismatch")
		}
	}

	openTCP := func() *gonet.TCPConn {
		t.Helper()

		conn, err := gonet.DialContextTCP(
			ctx,
			clientStack,
			address,
			ipv4.ProtocolNumber,
		)
		if err != nil {
			t.Fatal(err)
		}

		tcpConnections = append(
			tcpConnections,
			conn,
		)

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		verifyTCP(conn)

		return conn
	}

	openUDP := func() *gonet.UDPConn {
		t.Helper()

		conn, err := gonet.DialUDP(
			clientStack,
			nil,
			&address,
			ipv4.ProtocolNumber,
		)
		if err != nil {
			t.Fatal(err)
		}

		udpConnections = append(
			udpConnections,
			conn,
		)

		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}

		return conn
	}

	assertActive := func(tcpActive, udpActive int) {
		t.Helper()

		waitForCapacityCondition(
			t,
			ctx,
			"expected TCP and UDP active flows",
			func() bool {
				return r.lifecycle.Active() ==
					tcpActive+udpActive &&
					capacityMetric(
						t, ctx, r,
						"hyperv_connect.flow.active",
						"tcp", "", "",
					) == int64(tcpActive) &&
					capacityMetric(
						t, ctx, r,
						"hyperv_connect.flow.active",
						"udp", "", "",
					) == int64(udpActive)
			},
		)
	}

	assertAttempts := func(tcpCount, udpCount int) {
		t.Helper()

		if (tcpProvider.attempts.Load()-initialTCPAttempts) != testutil.CheckedUint64(t, tcpCount) ||
			(udpProvider.attempts.Load()-initialUDPAttempts) != testutil.CheckedUint64(t, udpCount) {
			t.Fatalf(
				"native attempts: TCP=%d UDP=%d, want TCP=%d UDP=%d",
				(tcpProvider.attempts.Load() - initialTCPAttempts),
				(udpProvider.attempts.Load() - initialUDPAttempts),
				tcpCount,
				udpCount,
			)
		}
	}

	assertActive(0, 0)
	assertAttempts(0, 0)

	for _, protocol := range []string{"tcp", "udp"} {
		for _, name := range []string{
			"requests",
			"rejections",
			"active",
			"completed",
		} {
			if got := capacityMetric(
				t, ctx, r,
				"hyperv_connect.flow."+name,
				protocol, "", "",
			); got != 0 {
				t.Fatalf(
					"inherited runtime metric: %s/%s=%d",
					protocol, name, got,
				)
			}
		}

		if got := capacityMetric(
			t, ctx, r,
			"hyperv_connect.audit.suppressed",
			protocol, "", "",
		); got != 0 {
			t.Fatalf(
				"inherited audit metric: %s=%d",
				protocol, got,
			)
		}
	}

	t.Log("PASS: Fresh runtime metrics and handler state")

	// Fill all production TCP session slots.
	for i := 0; i < tcpLimit; i++ {
		openTCP()
	}

	assertActive(tcpLimit, 0)
	assertAttempts(tcpLimit, 0)

	t.Logf(
		"PASS: TCP capacity reached: %d",
		tcpLimit,
	)

	// A full TCP manager must not reduce UDP capacity.
	for i := 0; i < udpLimit; i++ {
		verifyUDP(openUDP())
	}

	assertActive(tcpLimit, udpLimit)
	assertAttempts(tcpLimit, udpLimit)

	t.Logf(
		"PASS: Independent capacity: TCP=%d UDP=%d",
		tcpLimit,
		udpLimit,
	)

	// Reject one additional TCP session.
	rejectCtx, rejectCancel := context.WithTimeout(
		ctx,
		2*time.Second,
	)

	rejectedTCP, err := gonet.DialContextTCP(
		rejectCtx,
		clientStack,
		address,
		ipv4.ProtocolNumber,
	)

	rejectCancel()

	if rejectedTCP != nil {
		_ = rejectedTCP.Close()
	}

	if err == nil {
		t.Fatal("TCP capacity limit was not enforced")
	}

	waitForCapacityCondition(
		t,
		ctx,
		"TCP capacity rejection",
		func() bool {
			return capacityMetric(
				t, ctx, r,
				"hyperv_connect.flow.rejections",
				"tcp", "reason", "capacity",
			) == 1
		},
	)

	assertActive(tcpLimit, udpLimit)
	assertAttempts(tcpLimit, udpLimit)

	t.Log("PASS: TCP capacity rejection")

	// Reject one additional UDP flow.
	rejectedUDP := openUDP()

	if _, err := rejectedUDP.Write(
		[]byte("rejected UDP capacity probe"),
	); err != nil {
		t.Fatal(err)
	}

	waitForCapacityCondition(
		t,
		ctx,
		"UDP capacity rejection",
		func() bool {
			return capacityMetric(
				t, ctx, r,
				"hyperv_connect.flow.rejections",
				"udp", "reason", "capacity",
			) == 1
		},
	)

	_ = rejectedUDP.Close()

	assertActive(tcpLimit, udpLimit)
	assertAttempts(tcpLimit, udpLimit)

	t.Log("PASS: UDP capacity rejection")
	t.Log("PASS: No native delegation for rejected flows")

	// Existing connections remain usable after saturation.
	verifyTCP(tcpConnections[0])
	verifyUDP(udpConnections[0])

	t.Log("PASS: Existing flows remain operational")

	// Gracefully release exactly one TCP slot.
	firstTCP := tcpConnections[0]

	if err := firstTCP.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	if _, err := io.ReadAll(firstTCP); err != nil {
		t.Fatal(err)
	}

	_ = firstTCP.Close()

	assertActive(tcpLimit-1, udpLimit)

	t.Log("PASS: TCP session capacity released")

	// Recover the released slot while UDP remains saturated.
	recoveredTCP := openTCP()

	assertActive(tcpLimit, udpLimit)
	assertAttempts(tcpLimit+1, udpLimit)

	verifyTCP(recoveredTCP)
	verifyUDP(udpConnections[0])

	t.Log("PASS: TCP capacity recovery")
	t.Log("PASS: UDP saturation does not prevent TCP recovery")

	// Both scenarios begin with the same active flows.
	assertActive(tcpLimit, udpLimit)

	telemetryProvider := r.telemetry

	var finalSnapshot observability.DiagnosticSnapshot

	waitCtx, waitCancel := context.WithTimeout(
		context.WithoutCancel(parent),
		5*time.Second,
	)
	defer waitCancel()

	if directShutdown {
		if r.lifecycle.Context().Err() != nil ||
			ctx.Err() != nil {
			t.Fatal("runtime stopped before production shutdown")
		}

		t.Logf(
			"Calling production Shutdown with %d active handlers",
			r.lifecycle.Active(),
		)

		if err := r.Shutdown(host); err != nil { //nolint:contextcheck // Exercise the independent production shutdown budget.
			t.Fatal(err)
		}

		shutdownComplete = true

		if r.lifecycle.Context().Err() == nil {
			t.Fatal("production shutdown did not cancel runtime")
		}

		if r.telemetry != nil ||
			r.flowObserver != nil ||
			r.tcpAudit != nil ||
			r.udpAudit != nil ||
			len(r.auditRegistrations) != 0 {
			t.Fatal("telemetry resources remained after shutdown")
		}

		if _, err := telemetryProvider.Collect(waitCtx); err == nil {
			t.Fatal("telemetry provider remained usable")
		}

		t.Log("PASS: Production shutdown completed")
		t.Log("PASS: Telemetry provider released")
	} else {
		// Preserve the original explicit lifecycle-stop scenario.
		r.lifecycle.Stop()
	}

	if err := r.lifecycle.Wait(waitCtx); err != nil {
		t.Fatal(err)
	}

	if r.lifecycle.Active() != 0 {
		t.Fatal("remaining active forwarding handlers")
	}

	cancel()

	_ = guest.Close()
	_ = host.Close()

	workers.Wait()

	if directShutdown {
		finalSnapshot = extractShutdownSnapshot(t, sink.Bytes())

		t.Log("PASS: Exactly one final diagnostic snapshot")
	} else {
		data, err := r.telemetry.Collect(waitCtx)
		if err != nil {
			t.Fatal(err)
		}

		finalSnapshot, err = observability.BuildDiagnosticSnapshot(
			data,
			time.Now(),
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	assertAttempts(tcpLimit+1, udpLimit)

	expected := []struct {
		name      string
		protocol  string
		attribute string
		value     string
		want      int64
	}{
		{
			"hyperv_connect.flow.requests",
			"tcp", "", "",
			int64(tcpLimit + 2),
		},
		{
			"hyperv_connect.flow.requests",
			"udp", "", "",
			int64(udpLimit + 1),
		},
		{
			"hyperv_connect.flow.rejections",
			"tcp", "reason", "capacity", 1,
		},
		{
			"hyperv_connect.flow.rejections",
			"udp", "reason", "capacity", 1,
		},
		{
			"hyperv_connect.flow.active",
			"tcp", "", "", 0,
		},
		{
			"hyperv_connect.flow.active",
			"udp", "", "", 0,
		},
		{
			"hyperv_connect.flow.completed",
			"tcp", "outcome", "success", 1,
		},
		{
			"hyperv_connect.flow.completed",
			"tcp", "outcome", "cancelled",
			int64(tcpLimit),
		},
		{
			"hyperv_connect.flow.completed",
			"udp", "outcome", "cancelled",
			int64(udpLimit),
		},
		{
			"hyperv_connect.flow.completed",
			"tcp", "", "",
			int64(tcpLimit + 1),
		},
		{
			"hyperv_connect.flow.completed",
			"udp", "", "",
			int64(udpLimit),
		},
	}

	for _, metric := range expected {
		got := snapshotMetric(
			t,
			finalSnapshot,
			metric.name,
			metric.protocol,
			metric.attribute,
			metric.value,
		)

		if got != metric.want {
			t.Fatalf(
				"%s protocol=%s %s=%s: got %d, want %d",
				metric.name,
				metric.protocol,
				metric.attribute,
				metric.value,
				got,
				metric.want,
			)
		}
	}

	t.Log("PASS: Complete active handler drain")
	t.Log("PASS: Consistent lifecycle metrics")
}

// TestIntegratedRuntimeReinitialization exercises sequential
// runtime generations with shared host transport resources.
func TestIntegratedRuntimeReinitialization(t *testing.T) {
	parent, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	fixture := newForwardingHostFixture(t)

	for generation := 1; generation <= 2; generation++ {
		name := "generation-1"
		if generation == 2 {
			name = "generation-2"
		}

		if !t.Run(name, func(t *testing.T) {
			testIntegratedForwardingLifecycle(
				t,
				parent,
				true,
				fixture,
				config.ResourceSettings{},
			)
		}) {
			return
		}

		if err := parent.Err(); err != nil {
			t.Fatalf("shared host context cancelled: %v", err)
		}

		t.Log("PASS: Shared host context remains active")

		wantTCP := uint64(generation * (config.DefaultTCPMaxActiveSessions + 1))
		wantUDP := uint64(generation * config.DefaultUDPMaxActiveFlows)

		if fixture.tcpProvider.attempts.Load() != wantTCP ||
			fixture.udpProvider.attempts.Load() != wantUDP {
			t.Fatalf(
				"generation %d: incorrect cumulative native attempts",
				generation,
			)
		}

		t.Logf(
			"PASS: Runtime generation %d completed; cumulative TCP=%d UDP=%d",
			generation,
			wantTCP,
			wantUDP,
		)
	}

	t.Log("PASS: Sequential runtime reinitialization")
	t.Log("PASS: Shared host transport remains operational")
	t.Log("PASS: Independent runtime lifecycle metrics")
}

// TestIntegratedConfiguredForwardingCapacity validates independent
// resource settings across successive runtime generations.
func TestIntegratedConfiguredForwardingCapacity(t *testing.T) {
	parent, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	fixture := newForwardingHostFixture(t)

	tests := []struct {
		name     string
		tcp      config.ResourceLimit
		inFlight config.ResourceLimit
		udp      config.ResourceLimit
	}{
		{"generation-1", 2, 1, 3},
		{"generation-2", 3, 2, 2},
	}

	for _, tt := range tests {
		if !t.Run(tt.name, func(t *testing.T) {
			resources, err := (config.ResourceConfig{
				TCP: config.TCPResourceConfig{
					MaxActiveSessions: &tt.tcp,
					MaxInFlight:       &tt.inFlight,
				},
				UDP: config.UDPResourceConfig{
					MaxActiveFlows: &tt.udp,
				},
			}).Compile()
			if err != nil {
				t.Fatal(err)
			}

			testIntegratedForwardingLifecycle(
				t,
				parent,
				true,
				fixture,
				resources,
			)
		}) {
			return
		}

		if err := parent.Err(); err != nil {
			t.Fatalf("shared host context cancelled: %v", err)
		}
	}
}
