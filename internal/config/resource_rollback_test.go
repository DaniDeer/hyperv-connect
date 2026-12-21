package config

import (
	"net/netip"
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

func TestResourceRollbackPreservesCurrentPolicy(t *testing.T) {
	previous, err := DecodeCompiled(
		strings.NewReader(resourceRollbackDocument),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Model authorized changes made after deployment.
	currentDocument := strings.Replace(
		resourceRollbackDocument,
		"destination: 192.0.2.0/24",
		"destination: 192.0.2.10",
		1,
	)

	currentDocument = strings.Replace(
		currentDocument,
		"interval: 10s",
		"interval: 20s",
		1,
	)

	current, err := DecodeCompiled(
		strings.NewReader(
			currentDocument + resourceRollbackExtension,
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := DecodeCompiled(
		strings.NewReader(currentDocument),
	)
	if err != nil {
		t.Fatal(err)
	}

	permitted := netip.MustParseAddrPort("192.0.2.10:443")
	revoked := netip.MustParseAddrPort("192.0.2.20:443")

	previousPolicy := testAssignedPolicy(
		t, previous.Assignments(),
	)

	currentPolicy := testAssignedPolicy(
		t, current.Assignments(),
	)

	restoredPolicy := testAssignedPolicy(
		t, restored.Assignments(),
	)

	if !previousPolicy.AllowsTCP(revoked) {
		t.Fatal("previous policy fixture did not permit revoked destination")
	}

	if currentPolicy.AllowsTCP(revoked) ||
		restoredPolicy.AllowsTCP(revoked) {
		t.Fatal("rollback restored obsolete forwarding permission")
	}

	if !currentPolicy.AllowsTCP(permitted) ||
		!restoredPolicy.AllowsTCP(permitted) {
		t.Fatal("rollback removed current authorized forwarding")
	}

	if !reflect.DeepEqual(
		current.Assignments(),
		restored.Assignments(),
	) {
		t.Fatal("rollback changed current VM assignments or policies")
	}

	if reflect.DeepEqual(
		previous.Telemetry(),
		current.Telemetry(),
	) {
		t.Fatal("telemetry fixture did not change")
	}

	if !reflect.DeepEqual(
		current.Telemetry(),
		restored.Telemetry(),
	) {
		t.Fatal("rollback reverted updated telemetry settings")
	}

	t.Log("PASS: Revoked forwarding permission remains denied")
	t.Log("PASS: Current authorized forwarding remains available")
	t.Log("PASS: Updated operational settings remain preserved")
}
