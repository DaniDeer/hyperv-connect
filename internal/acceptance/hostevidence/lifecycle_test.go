package hostevidence

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func hostLifecycleTestIndex(
	t *testing.T,
	records []string,
	runtimeID uint64,
	message string,
	field string,
) int {
	t.Helper()

	for i, record := range records {
		if !strings.Contains(
			record,
			fmt.Sprintf(`"msg":%q`, message),
		) {
			continue
		}

		if runtimeID != 0 && !strings.Contains(
			record,
			fmt.Sprintf(`"runtime.id":%d,`, runtimeID),
		) && !strings.Contains(
			record,
			fmt.Sprintf(`"runtime.id":%d}`, runtimeID),
		) {
			continue
		}

		if field == "" || strings.Contains(record, field) {
			return i
		}
	}

	t.Fatalf("fixture event not found: %d/%s/%s", runtimeID, message, field)

	return -1
}

func assertHostLifecycleRejected(t *testing.T, records []string) {
	t.Helper()

	result, err := evaluateHostLifecycle(
		hostEvidenceTestSnapshot(t, records...),
	)

	if !errors.Is(err, errInvalidHostLifecycle) {
		t.Fatalf("invalid lifecycle error = %v", err)
	}

	if result != (hostLifecycleEvidence{}) {
		t.Fatal("invalid lifecycle returned successful evidence")
	}
}

func TestEvaluateHostLifecycleValid(t *testing.T) {
	result, err := evaluateHostLifecycle(
		hostEvidenceTestSnapshot(t, hostEvidenceTestLifecycleFixture()...),
	)
	if err != nil {
		t.Fatalf("evaluateHostLifecycle() failed: %v", err)
	}

	if result.identity.instanceID != testHostInstanceID ||
		result.identity.vmID != testHostVMID ||
		result.runtimeCount != 2 {
		t.Fatal("completed lifecycle identity not preserved")
	}
}

func TestEvaluateHostLifecycleFinalTransportCompleted(t *testing.T) {
	records := hostEvidenceTestLifecycleFixture()

	index := hostLifecycleTestIndex(
		t, records, 2, "runtime.transport.ended", "",
	)

	records[index] = hostEvidenceTestRuntimeRecord(
		2,
		"runtime.transport.ended",
		`,"outcome":"completed","reason":"completed"`,
	)

	result, err := evaluateHostLifecycle(
		hostEvidenceTestSnapshot(t, records...),
	)

	if err != nil || result.runtimeCount != 2 {
		t.Fatalf("completed final transport rejected: %v", err)
	}
}

func TestEvaluateHostLifecycleInvalidHostConfiguration(t *testing.T) {
	tests := []struct {
		old string
		new string
	}{
		{`"declarative"`, `"legacy"`},
		{`"authorized external test"`, `"disabled"`},
		{`"authorized_vms":1`, `"authorized_vms":2`},
		{`"authorized_vms":1`, `"authorized_vms":"1"`},
		{`"external_tcp.enabled":true`, `"external_tcp.enabled":false`},
		{`"external_udp.enabled":true`, `"external_udp.enabled":false`},
		{`"external_udp.enabled":true`, `"external_udp.enabled":"true"`},
	}

	for _, tt := range tests {
		t.Run(tt.new, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			records[0] = strings.Replace(
				records[0], tt.old, tt.new, 1,
			)

			assertHostLifecycleRejected(t, records)
		})
	}
}

func TestEvaluateHostLifecycleMissingEvents(t *testing.T) {
	tests := []struct {
		runtime uint64
		message string
		field   string
	}{
		{0, "host.started", ""},
		{0, "host.shutdown.requested", ""},
		{0, "host.stopped", ""},
		{1, "vm.connected", ""},
		{1, "network.ipv4.gateway.enabled", ""},
		{1, "dns.resolver.configured", ""},
		{1, "runtime.started", ""},
		{1, "runtime.transport.established", ""},
		{1, "runtime.transport.ended", ""},
		{1, "runtime.stopping", ""},
		{1, "runtime.stopped", ""},
		{1, "runtime.cleanup.completed", ""},
		{1, "service.started", `"service.kind":"dhcp"`},
		{1, "service.stopped", `"service.kind":"dhcp"`},
		{1, "runtime.shutdown.step.started", `"step":"close transport"`},
		{1, "runtime.shutdown.step.completed", `"step":"destroy network stack"`},
		{1, "metrics.snapshot", `"trigger":"shutdown"`},
		{2, "metrics.snapshot", `"trigger":"shutdown"`},
		{2, "runtime.cleanup.completed", ""},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d/%s/%s", tt.runtime, tt.message, tt.field), func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, tt.runtime, tt.message, tt.field,
			)

			records = append(records[:index], records[index+1:]...)

			assertHostLifecycleRejected(t, records)
		})
	}
}

func TestEvaluateHostLifecycleDuplicateEvents(t *testing.T) {
	tests := []struct {
		runtime uint64
		message string
		field   string
	}{
		{0, "host.started", ""},
		{0, "host.shutdown.requested", ""},
		{0, "host.stopped", ""},
		{1, "vm.connected", ""},
		{1, "runtime.started", ""},
		{1, "runtime.transport.established", ""},
		{1, "runtime.transport.ended", ""},
		{1, "service.started", `"service.kind":"dhcp"`},
		{1, "service.stopped", `"service.kind":"dhcp"`},
		{1, "runtime.shutdown.step.started", `"step":"close transport"`},
		{1, "metrics.snapshot", `"trigger":"shutdown"`},
		{1, "runtime.stopped", ""},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d/%s", tt.runtime, tt.message), func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, tt.runtime, tt.message, tt.field,
			)

			duplicate := append(
				append([]string(nil), records[:index]...),
				records[index],
			)

			duplicate = append(duplicate, records[index:]...)

			assertHostLifecycleRejected(t, duplicate)
		})
	}
}

func TestEvaluateHostLifecycleInvalidRuntimeFields(t *testing.T) {
	tests := []struct {
		message string
		field   string
		old     string
		new     string
	}{
		{
			"dns.resolver.configured", "",
			`"mode":"host"`, `"mode":"external"`,
		},
		{
			"service.started", `"service.kind":"dhcp"`,
			`"component":"gateway.service"`, `"component":"unknown"`,
		},
		{
			"service.started", `"service.kind":"dhcp"`,
			`"service.kind":"dhcp"`, `"service.kind":"unknown"`,
		},
		{
			"runtime.stopping", "",
			`"active_handlers":1`, `"active_handlers":-1`,
		},
		{
			"runtime.stopped", "",
			`"active_handlers":0`, `"active_handlers":1`,
		},
		{
			"runtime.stopped", "",
			`"duration_ns":1000`, `"duration_ns":-1`,
		},
		{
			"runtime.shutdown.step.completed", `"step":"close transport"`,
			`"duration_ns":100`, `"duration_ns":"100"`,
		},
		{
			"runtime.shutdown.step.started", `"step":"close transport"`,
			`"step":"close transport"`, `"step":"unknown step"`,
		},
		{
			"runtime.transport.ended", "",
			`"reason":"peer_eof"`, `"reason":"shutdown_closed"`,
		},
		{
			"runtime.transport.ended", "",
			`"reason":"peer_eof"`, `"reason":"unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.message+"/"+tt.new, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			index := hostLifecycleTestIndex(
				t, records, 1, tt.message, tt.field,
			)

			records[index] = strings.Replace(
				records[index], tt.old, tt.new, 1,
			)

			assertHostLifecycleRejected(t, records)
		})
	}
}

func TestEvaluateHostLifecycleInvalidOrdering(t *testing.T) {
	type eventRef struct {
		runtime uint64
		message string
		field   string
	}

	tests := []struct {
		name   string
		first  eventRef
		second eventRef
	}{
		{
			"runtime before initialization",
			eventRef{1, "runtime.started", ""},
			eventRef{1, "network.ipv4.gateway.enabled", ""},
		},
		{
			"transport before runtime startup",
			eventRef{1, "runtime.started", ""},
			eventRef{1, "runtime.transport.established", ""},
		},
		{
			"shutdown before transport termination",
			eventRef{1, "runtime.transport.ended", ""},
			eventRef{1, "runtime.stopping", ""},
		},
		{
			"shutdown step order",
			eventRef{1, "runtime.shutdown.step.started", `"step":"close transport"`},
			eventRef{1, "runtime.shutdown.step.started", `"step":"destroy network stack"`},
		},
		{
			"service stop after worker drain",
			eventRef{1, "service.stopped", `"service.kind":"dhcp"`},
			eventRef{1, "runtime.shutdown.step.completed", `"step":"drain service workers"`},
		},
		{
			"final snapshot before final step",
			eventRef{1, "metrics.snapshot", `"trigger":"shutdown"`},
			eventRef{1, "runtime.shutdown.step.completed", `"step":"destroy network stack"`},
		},
		{
			"runtime stop before final snapshot",
			eventRef{1, "metrics.snapshot", `"trigger":"shutdown"`},
			eventRef{1, "runtime.stopped", ""},
		},
		{
			"replacement before cleanup",
			eventRef{1, "runtime.cleanup.completed", ""},
			eventRef{2, "vm.connected", ""},
		},
		{
			"final transport before shutdown request",
			eventRef{0, "host.shutdown.requested", ""},
			eventRef{2, "runtime.transport.ended", ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := hostEvidenceTestLifecycleFixture()

			first := hostLifecycleTestIndex(
				t, records, tt.first.runtime, tt.first.message, tt.first.field,
			)

			second := hostLifecycleTestIndex(
				t, records, tt.second.runtime, tt.second.message, tt.second.field,
			)

			records[first], records[second] = records[second], records[first]

			assertHostLifecycleRejected(t, records)
		})
	}
}

func TestEvaluateHostLifecycleRuntimeBoundaries(t *testing.T) {
	t.Run("unknown runtime", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		records[1] = hostEvidenceTestRuntimeRecord(
			3, "vm.connected", "",
		)

		assertHostLifecycleRejected(t, records)
	})

	t.Run("runtime before connection", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		records = append(
			[]string{
				records[0],
				hostEvidenceTestRuntimeRecord(1, "runtime.unrelated", ""),
			},
			records[1:]...,
		)

		assertHostLifecycleRejected(t, records)
	})

	t.Run("runtime after cleanup", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := hostLifecycleTestIndex(
			t, records, 1, "runtime.cleanup.completed", "",
		)

		prefix := append([]string(nil), records[:index+1]...)

		prefix = append(
			prefix,
			hostEvidenceTestRuntimeRecord(1, "runtime.unrelated", ""),
		)

		assertHostLifecycleRejected(
			t,
			append(prefix, records[index+1:]...),
		)
	})

	t.Run("missing recovery", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := hostLifecycleTestIndex(
			t, records, 2, "vm.connected", "",
		)

		records = append(
			records[:index],
			hostEvidenceTestRecord("host.stopped", "INFO", ""),
		)

		assertHostLifecycleRejected(t, records)
	})

	t.Run("initial transport completed", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		index := hostLifecycleTestIndex(
			t, records, 1, "runtime.transport.ended", "",
		)

		records[index] = hostEvidenceTestRuntimeRecord(
			1,
			"runtime.transport.ended",
			`,"outcome":"completed","reason":"completed"`,
		)

		assertHostLifecycleRejected(t, records)
	})

	t.Run("event after host stop", func(t *testing.T) {
		records := hostEvidenceTestLifecycleFixture()

		records = append(
			records,
			hostEvidenceTestRecord("additional.event", "INFO", ""),
		)

		assertHostLifecycleRejected(t, records)
	})
}
