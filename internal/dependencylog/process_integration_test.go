package dependencylog

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	gvisorlog "gvisor.dev/gvisor/pkg/log"
)

const (
	processDiagnosticChild = "HVCONNECT_TEST_PROCESS_DIAGNOSTICS"
	diagnosticCanary       = "hvconnect-private-diagnostic-canary"
)

type processDiagnosticRecord struct {
	Message    string `json:"msg"`
	Level      string `json:"level"`
	Dependency string `json:"dependency"`
	Source     string `json:"diagnostic.source"`
	Service    string `json:"service.name"`
	Instance   string `json:"service.instance.id"`
}

// TestProcessDiagnostics executes the global logging installation
// in an isolated process so that other tests cannot be affected.
func TestProcessDiagnostics(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// #nosec G204 -- Re-execute the current test binary with fixed arguments.
	cmd := exec.CommandContext(
		t.Context(),
		executable,
		"-test.run=^TestProcessDiagnosticsChild$",
		"-test.v",
	)

	cmd.Env = append(
		os.Environ(),
		processDiagnosticChild+"=1",
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("diagnostic child process failed: %v\n%s", err, output)
	}

	if bytes.Contains(output, []byte(diagnosticCanary)) {
		t.Fatal("external diagnostic content leaked to process output")
	}

	if !bytes.Contains(
		output,
		[]byte("PROCESS DIAGNOSTICS VERIFIED"),
	) {
		t.Fatal("diagnostic child process did not complete verification")
	}

	t.Logf("%s", output)
}

// TestProcessDiagnosticsChild installs real process-wide
// dependency diagnostics only in the dedicated child process.
func TestProcessDiagnosticsChild(t *testing.T) {
	if os.Getenv(processDiagnosticChild) != "1" {
		t.Skip("requires isolated diagnostic child process")
	}

	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(
		&output,
		&slog.HandlerOptions{
			Level: slog.LevelDebug,
		},
	)).With(
		slog.String("service.name", "hyperv-connect"),
		slog.String("service.instance.id", "diagnostic-test"),
	)

	// OpenTelemetry documents forwarding of previously acquired
	// default error handlers on the first global installation.
	previousHandler := otel.GetErrorHandler()

	stop := InstallProcessDiagnostics(logger)
	defer stop()

	emitProcessDiagnostics(t, previousHandler)

	before := output.String()

	if strings.Contains(before, diagnosticCanary) {
		t.Fatal("external diagnostic content leaked to structured output")
	}

	assertProcessDiagnostics(t, before)

	stop()
	stop()

	// A stopped adapter must neither forward diagnostics to
	// the borrowed logger nor restore uncontrolled output.
	emitProcessDiagnostics(t, previousHandler)

	if output.String() != before {
		t.Fatal("process diagnostic delivery continued after stop")
	}

	t.Log("PROCESS DIAGNOSTICS VERIFIED")
}

func emitProcessDiagnostics(
	t *testing.T,
	previousHandler otel.ErrorHandler,
) {
	t.Helper()

	logrus.WithField(
		"external-value",
		diagnosticCanary,
	).Warn(diagnosticCanary)

	gvisorlog.Warningf(
		"external diagnostic: %s",
		diagnosticCanary,
	)

	otel.GetErrorHandler().Handle(
		errors.New(diagnosticCanary),
	)

	previousHandler.Handle(
		errors.New(diagnosticCanary),
	)

	// Exercise the SDK's real internal logging interface.
	// No network exporter or periodic reader is configured.
	provider := sdkmetric.NewMeterProvider()

	_ = provider.Meter("")
	_ = provider.Meter(diagnosticCanary)

	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func assertProcessDiagnostics(
	t *testing.T,
	output string,
) {
	t.Helper()

	counts := make(map[string]int)

	lines := strings.Split(
		strings.TrimSpace(output),
		"\n",
	)

	for _, line := range lines {
		var record processDiagnosticRecord

		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode process diagnostic: %v", err)
		}

		if record.Message != "dependency.diagnostic" {
			t.Errorf("unexpected event: %q", record.Message)
		}

		if record.Service != "hyperv-connect" ||
			record.Instance != "diagnostic-test" {
			t.Error("process logging identity was not preserved")
		}

		switch record.Dependency {
		case "gvisor-tap-vsock", "gvisor":
			if record.Level != "WARN" {
				t.Errorf(
					"unexpected network diagnostic level: %q",
					record.Level,
				)
			}

			counts[record.Dependency]++

		case "opentelemetry":
			switch record.Source {
			case "error_handler":
				if record.Level != "ERROR" {
					t.Error("unexpected error handler severity")
				}

			case "internal_logger":
				switch record.Level {
				case "DEBUG", "INFO", "WARN", "ERROR":
				default:
					t.Error("unexpected telemetry diagnostic severity")
				}

			default:
				t.Errorf(
					"unexpected telemetry diagnostic source: %q",
					record.Source,
				)
			}

			counts[record.Dependency+"/"+record.Source]++

		default:
			t.Errorf("unexpected dependency: %q", record.Dependency)
		}
	}

	expected := map[string]int{
		"gvisor-tap-vsock":            1,
		"gvisor":                      1,
		"opentelemetry/error_handler": 2,
	}

	for source, want := range expected {
		if got := counts[source]; got != want {
			t.Errorf(
				"%s: got %d diagnostics, want %d",
				source, got, want,
			)
		}
	}

	if counts["opentelemetry/internal_logger"] == 0 {
		t.Error("OpenTelemetry SDK internal diagnostic not observed")
	}

	t.Logf("Logrus diagnostics: %d", counts["gvisor-tap-vsock"])
	t.Logf("gVisor diagnostics: %d", counts["gvisor"])
	t.Logf(
		"OpenTelemetry internal diagnostics: %d",
		counts["opentelemetry/internal_logger"],
	)
	t.Logf(
		"OpenTelemetry error diagnostics: %d",
		counts["opentelemetry/error_handler"],
	)
}
