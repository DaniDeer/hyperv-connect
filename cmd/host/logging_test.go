package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/DaniDeer/go-logx/logx"
	"github.com/DaniDeer/hyperv-connect/internal/gateway"
)

func TestFinishHostLogging(t *testing.T) {
	operationErr := errors.New("sensitive-operation-detail")
	cleanupErr := errors.New("sensitive-cleanup-detail")

	tests := []struct {
		name        string
		runErr      error
		cleanupErr  error
		wantEvent   string
		wantCleanup bool
	}{
		{
			name:        "successful shutdown",
			wantEvent:   "host.stopped",
			wantCleanup: true,
		},
		{
			name:        "host operation failure",
			runErr:      operationErr,
			wantEvent:   "host.failed",
			wantCleanup: true,
		},
		{
			name:        "cleanup failure",
			cleanupErr:  cleanupErr,
			wantEvent:   "host.stopped",
			wantCleanup: true,
		},
		{
			name:        "combined failures",
			runErr:      operationErr,
			cleanupErr:  cleanupErr,
			wantEvent:   "host.failed",
			wantCleanup: true,
		},
		{
			name: "telemetry cleanup failure",
			runErr: errors.Join(
				errHostRuntimeTelemetryShutdown,
				operationErr,
			),
			wantEvent:   "host.failed",
			wantCleanup: true,
		},
		{
			name: "incomplete runtime shutdown",
			runErr: errors.Join(
				errHostRuntimeShutdown,
				operationErr,
			),
			wantCleanup: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var cleanupCalls int

			result := &logx.Result{
				Diagnostics: &logx.Diagnostics{},
				Logger: slog.New(
					slog.NewJSONHandler(&output, nil),
				),
				Cleanup: func() error {
					cleanupCalls++

					if !strings.Contains(
						output.String(),
						`"msg":"`+tt.wantEvent+`"`,
					) {
						t.Error(
							"final event must precede cleanup",
						)
					}

					return tt.cleanupErr
				},
			}

			var diagnosticOutput bytes.Buffer

			err := finishHostLogging(
				result,
				tt.runErr,
				&diagnosticOutput,
			)

			if tt.cleanupErr != nil &&
				diagnosticOutput.Len() == 0 {
				t.Error("cleanup failure report missing")
			}

			if tt.cleanupErr == nil &&
				diagnosticOutput.Len() != 0 {
				t.Error("unexpected diagnostic failure report")
			}

			if tt.runErr != nil &&
				!errors.Is(err, tt.runErr) {
				t.Error("host error not preserved")
			}

			if tt.cleanupErr != nil {
				if !errors.Is(err, errHostLoggingCleanup) {
					t.Error("cleanup failure not classified")
				}

				if !errors.Is(err, tt.cleanupErr) {
					t.Error("cleanup error not preserved")
				}
			}

			if tt.runErr == nil &&
				tt.cleanupErr == nil &&
				err != nil {
				t.Errorf("unexpected error: %v", err)
			}

			wantCalls := 0
			if tt.wantCleanup {
				wantCalls = 1
			}

			if cleanupCalls != wantCalls {
				t.Errorf(
					"cleanup calls = %d, want %d",
					cleanupCalls,
					wantCalls,
				)
			}

			if tt.wantEvent == "" && output.Len() != 0 {
				t.Error("unexpected final lifecycle event")
			}

			for _, detail := range []string{
				operationErr.Error(),
				cleanupErr.Error(),
			} {
				if strings.Contains(
					output.String(),
					detail,
				) {
					t.Error("sensitive error detail logged")
				}
			}
		})
	}
}

// TestFinishHostLoggingReportFailure verifies that failure
// of the independent reporting channel does not erase
// the underlying cleanup outcome.
func TestFinishHostLoggingReportFailure(t *testing.T) {
	cleanupErr := errors.New("cleanup error")
	reportErr := errors.New("report error")

	result := &logx.Result{
		Logger:      slog.New(slog.DiscardHandler),
		Diagnostics: &logx.Diagnostics{},
		Cleanup: func() error {
			return cleanupErr
		},
	}

	err := finishHostLogging(
		result,
		nil,
		failingDiagnosticWriter{err: reportErr},
	)

	for _, expected := range []error{
		errHostLoggingCleanup,
		errHostLoggingReport,
		cleanupErr,
		reportErr,
	} {
		if !errors.Is(err, expected) {
			t.Errorf("missing failure evidence: %v", expected)
		}
	}
}

func TestClassifyRuntimeShutdownError(t *testing.T) {
	if err := classifyRuntimeShutdownError(nil); err != nil {
		t.Fatal("successful shutdown misclassified")
	}

	cause := errors.New("runtime cleanup failure")

	networkErr := classifyRuntimeShutdownError(cause)

	if !errors.Is(networkErr, errHostRuntimeShutdown) {
		t.Error("network shutdown failure not classified")
	}

	if !errors.Is(networkErr, cause) {
		t.Error("network shutdown cause not preserved")
	}

	telemetryErr := classifyRuntimeShutdownError(
		errors.Join(
			gateway.ErrRuntimeTelemetryShutdown,
			cause,
		),
	)

	if !errors.Is(telemetryErr, errHostRuntimeTelemetryShutdown) {
		t.Error("telemetry shutdown failure not classified")
	}

	if errors.Is(telemetryErr, errHostRuntimeShutdown) {
		t.Error("telemetry failure misclassified as incomplete network shutdown")
	}

	if !errors.Is(telemetryErr, cause) {
		t.Error("telemetry shutdown cause not preserved")
	}

	if hostFailureReason(telemetryErr) !=
		"runtime_telemetry_shutdown_failed" {
		t.Error("incorrect bounded diagnostic category")
	}
}
