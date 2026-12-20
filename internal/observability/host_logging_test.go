package observability

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

func TestManagedHostLoggerDefaults(t *testing.T) {
	settings, err := (config.LoggingConfig{}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	result, err := NewManagedHostLogger(settings)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := result.Cleanup(); err != nil {
			t.Errorf("cleanup logger: %v", err)
		}
	})

	if result.Logger == nil {
		t.Fatal("expected host logger")
	}

	if !result.Logger.Enabled(t.Context(), slog.LevelInfo) {
		t.Error("default console must enable INFO")
	}

	if result.Logger.Enabled(t.Context(), slog.LevelDebug) {
		t.Error("default console must disable DEBUG")
	}

	if result.File != nil {
		t.Error("default logging must not acquire a file sink")
	}
}

func TestManagedHostLoggerFileDelivery(t *testing.T) {
	dir := t.TempDir()
	enabled := false

	settings, err := (config.LoggingConfig{
		Console: config.ConsoleLoggingConfig{
			Enabled: &enabled,
		},
		File: &config.FileLoggingConfig{
			Path:  filepath.Join(dir, "host.jsonl"),
			Level: "debug",
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	result, err := NewManagedHostLogger(settings)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := result.Cleanup(); err != nil {
			t.Errorf("cleanup logger: %v", err)
		}
	})

	if result.File == nil {
		t.Fatal("expected managed file sink")
	}

	if !result.Logger.Enabled(t.Context(), slog.LevelDebug) {
		t.Fatal("expected DEBUG file logging")
	}

	result.Logger.Debug("test.host")

	runtimeLogger := NewRuntimeLogger(
		result.Logger,
		"opaque-test-reference",
		1,
	)

	runtimeLogger.Info("test.runtime")

	if err := result.Cleanup(); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close test root: %v", err)
		}
	})

	data, err := root.ReadFile("host.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	type record struct {
		Message    string `json:"msg"`
		Level      string `json:"level"`
		Service    string `json:"service.name"`
		InstanceID string `json:"service.instance.id"`
		VMID       string `json:"vm.id"`
		RuntimeID  uint64 `json:"runtime.id"`
	}

	decoder := json.NewDecoder(bytes.NewReader(data))

	var host record
	var runtime record

	if err := decoder.Decode(&host); err != nil {
		t.Fatal(err)
	}

	if err := decoder.Decode(&runtime); err != nil {
		t.Fatal(err)
	}

	var additional record

	if err := decoder.Decode(&additional); !errors.Is(err, io.EOF) {
		t.Fatalf("expected exactly two records, got %v", err)
	}

	if host.Message != "test.host" || host.Level != "DEBUG" {
		t.Errorf("unexpected host record: %+v", host)
	}

	if runtime.Message != "test.runtime" || runtime.Level != "INFO" {
		t.Errorf("unexpected runtime record: %+v", runtime)
	}

	if host.Service != ServiceName || runtime.Service != ServiceName {
		t.Error("service identity not preserved")
	}

	identity, err := hex.DecodeString(host.InstanceID)
	if err != nil || len(identity) != 16 {
		t.Error("invalid service instance identity")
	}

	if runtime.InstanceID != host.InstanceID {
		t.Error("runtime must share the host service instance identity")
	}

	if host.VMID != "" || host.RuntimeID != 0 {
		t.Error("host record must not contain runtime identity")
	}

	if runtime.VMID != "opaque-test-reference" ||
		runtime.RuntimeID != 1 {
		t.Error("runtime identity not preserved")
	}
}

func TestManagedHostLoggerFileAcquisitionFailure(t *testing.T) {
	settings, err := (config.LoggingConfig{
		File: &config.FileLoggingConfig{
			Path: filepath.Join(
				t.TempDir(),
				"missing",
				"host.jsonl",
			),
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	result, err := NewManagedHostLogger(settings)

	if result != nil {
		if cleanupErr := result.Cleanup(); cleanupErr != nil {
			t.Errorf("cleanup unexpected result: %v", cleanupErr)
		}

		t.Fatal("unexpected logger result after acquisition failure")
	}

	if err == nil {
		t.Fatal("expected file acquisition error")
	}
}
