package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/gateway"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
)

func TestManagedHostRuntimeLoggingLifecycle(t *testing.T) {
	dir := t.TempDir()
	consoleEnabled := false

	settings, err := (config.TelemetryConfig{
		Logging: config.LoggingConfig{
			Console: config.ConsoleLoggingConfig{
				Enabled: &consoleEnabled,
			},
			File: &config.FileLoggingConfig{
				Path:  filepath.Join(dir, "host.jsonl"),
				Level: "info",
			},
		},
		Metrics: config.MetricsConfig{
			Output:     config.MetricOutputLocal,
			OnShutdown: true,
		},
	}).Compile()
	if err != nil {
		t.Fatal(err)
	}

	result, err := observability.NewManagedHostLogger(
		settings.Logging(),
	)
	if err != nil {
		t.Fatal(err)
	}

	safeToCleanup := true

	t.Cleanup(func() {
		if !safeToCleanup {
			return
		}

		if err := result.Cleanup(); err != nil {
			t.Errorf("logger cleanup: %v", err)
		}
	})

	generate, err := observability.NewVMReferenceGenerator()
	if err != nil {
		t.Fatal(err)
	}

	const rawVMID = "00000000-0000-4000-8000-000000000001"

	reference := generate(rawVMID)

	runtimeLogger := observability.NewRuntimeLogger(
		result.Logger,
		reference,
		1,
	)

	p, err := policy.New("")
	if err != nil {
		t.Fatal(err)
	}

	runtime, initErr := gateway.NewRuntime(
		t.Context(),
		p,
		gateway.ForwardingAuditOnly,
		nil,
		settings,
		runtimeLogger,
		config.ResourceSettings{},
	)

	safeToCleanup = false

	if initErr == nil {
		runtimeLogger.Info("runtime.started")
	}

	shutdownErr := runtime.Shutdown(nil)

	safeToCleanup = shutdownErr == nil ||
		errors.Is(
			shutdownErr,
			gateway.ErrRuntimeTelemetryShutdown,
		)

	if initErr != nil {
		t.Fatal(initErr)
	}

	if shutdownErr != nil {
		t.Fatal(shutdownErr)
	}

	runtimeLogger.Info("runtime.cleanup.completed")

	var diagnostics bytes.Buffer

	if err := finishHostLogging(
		result,
		nil,
		&diagnostics,
	); err != nil {
		t.Fatal(err)
	}

	if diagnostics.Len() != 0 {
		t.Error("unexpected logging diagnostics")
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	data, err := root.ReadFile("host.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Contains(data, []byte(rawVMID)) {
		t.Fatal("raw VM identity exposed in managed file output")
	}

	decoder := json.NewDecoder(bytes.NewReader(data))

	type record struct {
		Message     string `json:"msg"`
		Service     string `json:"service.name"`
		InstanceID  string `json:"service.instance.id"`
		VMID        string `json:"vm.id"`
		RuntimeID   uint64 `json:"runtime.id"`
		Trigger     string `json:"trigger"`
		Step        string `json:"step"`
		DurationNS  *int64 `json:"duration_ns"`
		ServiceKind string `json:"service.kind"`
		Protocol    string `json:"protocol"`
		Component   string `json:"component"`
		Mode        string `json:"mode"`
	}

	expected := []string{
		"runtime.started",
		"runtime.stopping",
		"metrics.snapshot",
		"runtime.stopped",
		"runtime.cleanup.completed",
		"host.stopped",
	}

	expectedSteps := []string{
		"close transport",
		"stop internal services",
		"drain admitted handlers",
		"drain service workers",
		"destroy network stack",
	}

	expectedServices := []string{
		"dhcp/udp",
		"dns/udp",
		"dns/tcp",
		"http/tcp",
		"udp/udp",
	}

	startedServices := make(map[string]int)
	stoppedServices := make(map[string]int)

	var resolverEvents int
	var stepPosition int
	var position int
	var instanceID string
	var lastMessage string
	var shutdownSnapshots int

	for {
		var event record

		err := decoder.Decode(&event)

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		lastMessage = event.Message

		if event.Service != observability.ServiceName ||
			event.InstanceID == "" {
			t.Fatal("missing service identity")
		}

		if instanceID == "" {
			instanceID = event.InstanceID
		}

		if event.InstanceID != instanceID {
			t.Fatal("inconsistent service instance identity")
		}

		switch event.Message {
		case "service.started", "service.stopped":
			if event.VMID != reference ||
				event.RuntimeID != 1 ||
				event.Component != "gateway.service" {
				t.Error("service event missing expected context")
			}

			key := event.ServiceKind + "/" + event.Protocol

			if event.Message == "service.started" {
				startedServices[key]++
			} else {
				stoppedServices[key]++

				if startedServices[key] != 1 {
					t.Errorf("service stopped without one start: %s", key)
				}
			}

			if shutdownSnapshots != 0 {
				t.Error("service event emitted after final metric snapshot")
			}

		case "service.failed", "service.shutdown.failed":
			t.Errorf("unexpected service failure: %+v", event)

		case "dns.resolver.configured":
			resolverEvents++

			if event.Mode != "local" ||
				event.VMID != reference ||
				event.RuntimeID != 1 {
				t.Error("unexpected DNS resolver evidence")
			}
		}

		if event.Message == "runtime.shutdown.step.started" ||
			event.Message == "runtime.shutdown.step.completed" {
			if stepPosition >= len(expectedSteps)*2 {
				t.Fatal("unexpected additional shutdown step")
			}

			if event.Step != expectedSteps[stepPosition/2] {
				t.Fatalf("unexpected shutdown step: %s", event.Step)
			}

			if stepPosition%2 == 0 {
				if event.Message != "runtime.shutdown.step.started" {
					t.Fatal("shutdown step completion preceded start")
				}
			} else {
				if event.Message != "runtime.shutdown.step.completed" {
					t.Fatal("shutdown step completion missing")
				}

				if event.DurationNS == nil ||
					*event.DurationNS < 0 {
					t.Error("invalid shutdown step duration")
				}
			}

			if event.VMID != reference ||
				event.RuntimeID != 1 {
				t.Error("shutdown step missing runtime identity")
			}

			stepPosition++
		}

		if position >= len(expected) ||
			event.Message != expected[position] {
			continue
		}

		position++

		if event.Message == "host.stopped" {
			if event.VMID != "" || event.RuntimeID != 0 {
				t.Error("host event inherited runtime identity")
			}

			continue
		}

		if event.VMID != reference ||
			event.RuntimeID != 1 {
			t.Error("runtime event missing expected identity")
		}

		if event.Message == "metrics.snapshot" {
			if event.Trigger != "shutdown" {
				t.Error("expected final shutdown metric snapshot")
			}

			shutdownSnapshots++
		}
	}

	for _, service := range expectedServices {
		if startedServices[service] != 1 ||
			stoppedServices[service] != 1 {
			t.Errorf(
				"incorrect service lifecycle for %s: started=%d stopped=%d",
				service,
				startedServices[service],
				stoppedServices[service],
			)
		}
	}

	if len(startedServices) != len(expectedServices) ||
		len(stoppedServices) != len(expectedServices) {
		t.Error("unexpected service lifecycle inventory")
	}

	if resolverEvents != 1 {
		t.Error("expected exactly one DNS resolver configuration event")
	}

	if stepPosition != len(expectedSteps)*2 {
		t.Error("incomplete structured shutdown evidence")
	}

	if position != len(expected) {
		t.Fatal("expected lifecycle event sequence not delivered")
	}

	if shutdownSnapshots != 1 {
		t.Error("expected one final metric snapshot")
	}

	if lastMessage != "host.stopped" {
		t.Error("final host lifecycle event not delivered last")
	}
}
