package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestLogRuntimeTransportEnd(t *testing.T) {
	tests := []struct {
		reason      string
		wantReason  string
		wantOutcome string
		wantLevel   string
	}{
		{
			"completed", "completed", "completed", "INFO",
		},
		{
			"peer_eof", "peer_eof", "interrupted", "INFO",
		},
		{
			"shutdown_closed", "shutdown_closed", "interrupted", "INFO",
		},
		{
			"shutdown_cancelled", "shutdown_cancelled", "interrupted", "INFO",
		},
		{
			"setup_failed", "setup_failed", "failed", "ERROR",
		},
		{
			"transport_error", "transport_error", "failed", "ERROR",
		},
		{
			"service_failed", "service_failed", "failed", "ERROR",
		},
		{
			"sensitive-network-detail",
			"transport_error",
			"failed",
			"ERROR",
		},
	}

	for _, tt := range tests {
		t.Run(tt.reason, func(t *testing.T) {
			var output bytes.Buffer

			logger := slog.New(
				slog.NewJSONHandler(&output, nil),
			).With(slog.Uint64("runtime.id", 1))

			logRuntimeTransportEnd(logger, tt.reason)

			var record struct {
				Message   string `json:"msg"`
				Level     string `json:"level"`
				Outcome   string `json:"outcome"`
				Reason    string `json:"reason"`
				RuntimeID uint64 `json:"runtime.id"`
			}

			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}

			if record.Message != "runtime.transport.ended" ||
				record.Level != tt.wantLevel ||
				record.Outcome != tt.wantOutcome ||
				record.Reason != tt.wantReason ||
				record.RuntimeID != 1 {
				t.Errorf("unexpected transport termination record: %+v", record)
			}

			if strings.Contains(output.String(), "sensitive-network-detail") {
				t.Error("untrusted diagnostic value leaked")
			}
		})
	}
}
