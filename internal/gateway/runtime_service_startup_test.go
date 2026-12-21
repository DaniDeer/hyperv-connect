package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

func TestRuntimeServiceStartupMarkers(t *testing.T) {
	p, err := policy.NewWithUDP("", "")
	if err != nil {
		t.Fatal(err)
	}

	sink := &flowLogSink{}

	logger := slog.New(
		slog.NewJSONHandler(sink, nil),
	)

	r, err := NewRuntime(
		t.Context(),
		p,
		ForwardingExternalTest,
		&securityProbeTransport{},
		config.TelemetrySettings{},
		logger,
		config.ResourceSettings{},
	)

	defer func() {
		if err := r.Shutdown(nil); err != nil {
			t.Errorf("runtime shutdown: %v", err)
		}
	}()

	if err != nil {
		t.Fatal(err)
	}

	// All service startup markers must already exist when
	// NewRuntime returns, independently of worker scheduling.
	decoder := json.NewDecoder(
		bytes.NewReader(sink.snapshot()),
	)

	expected := map[string]int{
		"http/tcp": 1,
		"udp/udp":  1,
		"dns/udp":  1,
		"dns/tcp":  1,
		"dhcp/udp": 1,
	}

	for {
		var record struct {
			Message  string `json:"msg"`
			Service  string `json:"service.kind"`
			Protocol string `json:"protocol"`
		}

		err := decoder.Decode(&record)

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		if record.Message != "service.started" {
			continue
		}

		key := record.Service + "/" + record.Protocol

		if expected[key] != 1 {
			t.Errorf("unexpected or duplicate service startup: %s", key)
			continue
		}

		delete(expected, key)
	}

	if len(expected) != 0 {
		t.Errorf("missing synchronous service startup markers: %v", expected)
	}
}
