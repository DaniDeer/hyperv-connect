package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
)

func TestLogServiceTermination(t *testing.T) {
	sensitiveErr := errors.New("sensitive diagnostic detail")

	tests := []struct {
		name       string
		stopping   bool
		err        error
		wantEvent  string
		wantLevel  string
		wantReason string
	}{
		{
			name:      "normal shutdown",
			stopping:  true,
			wantEvent: "service.stopped",
			wantLevel: "INFO",
		},
		{
			name:      "cancelled shutdown",
			stopping:  true,
			err:       context.Canceled,
			wantEvent: "service.stopped",
			wantLevel: "INFO",
		},
		{
			name:      "EOF during shutdown",
			stopping:  true,
			err:       io.EOF,
			wantEvent: "service.stopped",
			wantLevel: "INFO",
		},
		{
			name:      "closed network during shutdown",
			stopping:  true,
			err:       net.ErrClosed,
			wantEvent: "service.stopped",
			wantLevel: "INFO",
		},
		{
			name:     "wrapped HTTP shutdown",
			stopping: true,
			err: fmt.Errorf(
				"internal detail: %w",
				http.ErrServerClosed,
			),
			wantEvent: "service.stopped",
			wantLevel: "INFO",
		},
		{
			name:       "unexpected successful return",
			wantEvent:  "service.failed",
			wantLevel:  "ERROR",
			wantReason: "unexpected_exit",
		},
		{
			name:       "unexpected service error",
			err:        sensitiveErr,
			wantEvent:  "service.failed",
			wantLevel:  "ERROR",
			wantReason: "serve_failed",
		},
		{
			name:       "unexpected shutdown error",
			stopping:   true,
			err:        sensitiveErr,
			wantEvent:  "service.shutdown.failed",
			wantLevel:  "WARN",
			wantReason: "serve_failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer

			logger := slog.New(
				slog.NewJSONHandler(&output, nil),
			)

			logServiceTermination(
				logger,
				tt.stopping,
				tt.err,
			)

			var record struct {
				Message string `json:"msg"`
				Level   string `json:"level"`
				Reason  string `json:"reason"`
			}

			if err := json.Unmarshal(
				output.Bytes(),
				&record,
			); err != nil {
				t.Fatal(err)
			}

			if record.Message != tt.wantEvent ||
				record.Level != tt.wantLevel ||
				record.Reason != tt.wantReason {
				t.Errorf(
					"unexpected service termination record: %+v",
					record,
				)
			}

			if bytes.Contains(
				output.Bytes(),
				[]byte(sensitiveErr.Error()),
			) {
				t.Error("sensitive service error exposed")
			}
		})
	}
}
