package config

import (
	"reflect"
	"strings"
	"testing"
)

const resourceRollbackDocument = testConfigurationPrefix + `
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.0/24
          ports: [443]
    udp:
      default: deny

telemetry:
  logging:
    console:
      enabled: true
      level: info
  metrics:
    output: local
    interval: 10s
    onShutdown: true
`

const resourceRollbackExtension = `
resources:
  tcp:
    maxActiveSessions: 2
  dns:
    maxConcurrentLookups: 1
`

func TestResourceConfigurationRollbackCompatibility(t *testing.T) {
	original, err := DecodeCompiled(
		strings.NewReader(resourceRollbackDocument),
	)
	if err != nil {
		t.Fatal(err)
	}

	upgraded, err := DecodeCompiled(
		strings.NewReader(
			resourceRollbackDocument + resourceRollbackExtension,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(
		original.Assignments(),
		upgraded.Assignments(),
	) {
		t.Fatal("resource configuration changed VM assignments or policies")
	}

	if !reflect.DeepEqual(
		original.Telemetry(),
		upgraded.Telemetry(),
	) {
		t.Fatal("resource configuration changed telemetry settings")
	}

	if upgraded.Resources().TCPMaxActiveSessions() != 2 ||
		upgraded.Resources().DNSMaxConcurrentLookups() != 1 {
		t.Fatal("custom resource limits were not applied")
	}

	restored, err := DecodeCompiled(
		strings.NewReader(resourceRollbackDocument),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(original, restored) {
		t.Fatal("restored configuration changed the compiled contract")
	}

	if restored.Resources().TCPMaxActiveSessions() !=
		DefaultTCPMaxActiveSessions ||
		restored.Resources().DNSMaxConcurrentLookups() !=
			DefaultDNSMaxLookups {
		t.Fatal("restored configuration did not recover resource defaults")
	}

	t.Log("PASS: Existing configuration accepted")
	t.Log("PASS: Resource configuration preserves authorization and telemetry")
	t.Log("PASS: Restored configuration recovers default resource settings")
}
