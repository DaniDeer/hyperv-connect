package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

func TestRuntimeDiagnosticsCombinedLifecycle(t *testing.T) {
	document := testutil.HostConfiguration + `
telemetry:
  metrics:
    output: local
    interval: 5s
    onShutdown: true
`

	cfg, err := config.DecodeCompiled(
		strings.NewReader(document),
	)
	if err != nil {
		t.Fatal(err)
	}

	sink := &runtimePeriodicSink{}

	r := &Runtime{
		telemetrySettings: cfg.Telemetry(),
		lifecycle:         lifecycle.New(context.Background()),
		telemetry: observability.NewLocal(
			slog.New(slog.NewJSONHandler(sink, nil)),
		),
	}

	t.Cleanup(func() {
		r.lifecycle.Stop()
		r.workers.Wait()

		if err := r.shutdownObservability(); err != nil {
			t.Error(err)
		}
	})

	if err := r.initializeObservability(); err != nil {
		t.Fatal(err)
	}

	provider := r.telemetry
	ctx := r.lifecycle.Context()

	r.flowObserver.Requested(
		ctx,
		observability.ProtocolTCP,
	)

	_, flow := r.flowObserver.StartFlow(
		ctx,
		observability.ProtocolTCP,
	)

	flow.Connected(
		observability.OutcomeSuccess,
		time.Millisecond,
	)

	r.startPeriodicCollection()

	type entry struct {
		Message  string                           `json:"msg"`
		Trigger  string                           `json:"trigger"`
		Snapshot observability.DiagnosticSnapshot `json:"snapshot"`
	}

	readEntries := func() []entry {
		t.Helper()

		raw := bytes.TrimSpace(sink.snapshot())

		if len(raw) == 0 {
			return nil
		}

		var entries []entry

		for _, line := range bytes.Split(raw, []byte("\n")) {
			var item entry

			if err := json.Unmarshal(line, &item); err != nil {
				t.Fatal(err)
			}

			entries = append(entries, item)
		}

		return entries
	}

	waitCtx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

waitForSnapshot:
	for {
		if len(readEntries()) > 0 {
			break waitForSnapshot
		}

		select {
		case <-waitCtx.Done():
			t.Fatal("periodic snapshot was not emitted")

		case <-ticker.C:
		}
	}

	// Finish the flow after the first periodic collection.
	flow.Finish(
		observability.OutcomeSuccess,
		observability.Transfer{
			SentBytes:     1024,
			ReceivedBytes: 2048,
		},
	)

	if err := r.Shutdown(nil); err != nil {
		t.Fatal(err)
	}

	entries := readEntries()

	if len(entries) < 2 {
		t.Fatal("missing periodic or final snapshot")
	}

	var periodicCount int
	var shutdownCount int

	for i, item := range entries {
		if item.Message != "metrics.snapshot" ||
			item.Snapshot.Service != "hyperv-connect" ||
			item.Snapshot.SchemaVersion != 1 {
			t.Fatal("unexpected diagnostic record")
		}

		switch item.Trigger {
		case "periodic":
			periodicCount++

			if shutdownCount != 0 {
				t.Fatal("periodic output continued after final snapshot")
			}

		case "shutdown":
			shutdownCount++

			if i != len(entries)-1 {
				t.Fatal("final snapshot was not the last record")
			}

		default:
			t.Fatal("unexpected diagnostic trigger")
		}
	}

	if periodicCount == 0 || shutdownCount != 1 {
		t.Fatal("incorrect snapshot lifecycle")
	}

	// The first periodic snapshot must observe an active flow.
	var activeFound bool

	for _, point := range entries[0].Snapshot.Metrics {
		if point.Name == "hyperv_connect.flow.active" &&
			point.Attributes["protocol"] == "tcp" {
			if point.Value == nil || *point.Value != 1 {
				t.Fatal("incorrect periodic active flow count")
			}

			activeFound = true
		}
	}

	if !activeFound {
		t.Fatal("periodic snapshot omitted active flow")
	}

	// Reuse the established final accounting assertions.
	raw := bytes.TrimSpace(sink.snapshot())
	lines := bytes.Split(raw, []byte("\n"))

	assertFinalRuntimeSnapshot(
		t,
		lines[len(lines)-1],
	)

	if r.telemetry != nil ||
		r.flowObserver != nil ||
		r.tcpAudit != nil ||
		r.udpAudit != nil ||
		len(r.auditRegistrations) != 0 {
		t.Fatal("telemetry resources remained after shutdown")
	}

	if _, err := provider.Collect(
		context.Background(),
	); err == nil {
		t.Fatal("provider remained usable after shutdown")
	}

	before := sink.snapshot()

	if err := r.shutdownObservability(); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(before, sink.snapshot()) {
		t.Fatal("repeated cleanup generated additional output")
	}
}
