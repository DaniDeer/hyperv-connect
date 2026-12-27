package hostevidence

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
)

func shutdownProbeTestExpectation() ShutdownExpectation {
	baseline := time.Date(
		2026, 12, 23, 12, 1, 0, 0, time.UTC,
	)

	return ShutdownExpectation{
		InstanceID:          testHostInstanceID,
		VMID:                testHostVMID,
		RuntimeID:           2,
		BaselineTime:        baseline,
		ReadinessAcceptedAt: baseline.Add(time.Second),
		ActiveTime:          baseline.Add(2 * time.Second),
		TCPRequests:         2,
		UDPRequests:         1,
	}
}

func shutdownProbeTestMetric(
	t *testing.T,
	at time.Time,
	tcpActive, udpActive, tcpRequests, udpRequests uint64,
) string {
	t.Helper()

	records := []string{
		hostEvidenceTestMetricEvent(
			2,
			"periodic",
			hostEvidenceTestMetric(
				"flow.active", "tcp", tcpActive, "", "", false,
			),
			hostEvidenceTestMetric(
				"flow.active", "udp", udpActive, "", "", false,
			),
			hostEvidenceTestMetric(
				"flow.requests", "tcp", tcpRequests, "", "", true,
			),
			hostEvidenceTestMetric(
				"flow.requests", "udp", udpRequests, "", "", true,
			),
		),
	}

	flowFixtureSetField(
		t,
		records,
		0,
		"time",
		strconv.Quote(at.Format(time.RFC3339Nano)),
	)

	return records[0]
}

func shutdownProbeAppendFinalMetrics(
	t *testing.T,
	records []string,
	metrics ...string,
) {
	t.Helper()

	index := flowFixtureIndex(
		t, records, 2, "metrics.snapshot", "trigger", "shutdown",
	)

	record := flowFixtureObject(t, []byte(records[index]))
	snapshot := flowFixtureObject(t, record["snapshot"])

	var points []json.RawMessage

	if err := json.Unmarshal(snapshot["metrics"], &points); err != nil {
		t.Fatal(err)
	}

	for _, metric := range metrics {
		points = append(points, json.RawMessage(metric))
	}

	snapshot["metrics"] = flowFixtureMarshal(t, points)
	record["snapshot"] = flowFixtureMarshal(t, snapshot)
	records[index] = string(flowFixtureMarshal(t, record))
}

func shutdownProbeTestFixture(t *testing.T) []string {
	t.Helper()

	expected := shutdownProbeTestExpectation()
	records := hostEvidenceTestLifecycleFixture()

	periodic := flowFixtureIndex(
		t, records, 2, "metrics.snapshot", "trigger", "periodic",
	)

	records[periodic] = shutdownProbeTestMetric(
		t, expected.ActiveTime, 1, 1, 3, 2,
	)

	records = slices.Insert(
		records,
		periodic,
		hostEvidenceTestRuntimeRecord(
			2,
			"flow.closed",
			`,"component":"forwarder","protocol":"udp","mode":"authorized external test","outcome":"idle_timeout","sent_datagrams":3,"received_datagrams":3,"sent_bytes":87,"received_bytes":360`,
		),
		shutdownProbeTestMetric(
			t, expected.BaselineTime, 0, 0, 2, 1,
		),
	)

	shutdown := flowFixtureIndex(
		t, records, 0, "host.shutdown.requested", "", "",
	)

	records = slices.Insert(
		records,
		shutdown+1,
		hostEvidenceTestRuntimeRecord(
			2,
			"flow.closed",
			`,"component":"forwarder","protocol":"tcp","mode":"authorized external test","outcome":"cancelled","sent_bytes":0,"received_bytes":0`,
		),
	)

	flowFixtureSetMetric(
		t, records, 2,
		"flow.datagrams", "udp", "direction", "outbound", 4,
	)

	flowFixtureSetMetric(
		t, records, 2,
		"flow.datagrams", "udp", "direction", "inbound", 4,
	)

	flowFixtureSetMetric(
		t, records, 2,
		"flow.bytes", "udp", "direction", "outbound", 116,
	)

	flowFixtureSetMetric(
		t, records, 2,
		"flow.bytes", "udp", "direction", "inbound", 480,
	)

	shutdownProbeAppendFinalMetrics(
		t,
		records,
		hostEvidenceTestMetric(
			"flow.requests", "tcp", 3, "", "", true,
		),
		hostEvidenceTestMetric(
			"flow.requests", "udp", 2, "", "", true,
		),
		hostEvidenceTestMetric(
			"flow.completed", "tcp", 1, "outcome", "cancelled", true,
		),
		hostEvidenceTestMetric(
			"flow.completed", "udp", 1, "outcome", "idle_timeout", true,
		),
	)

	final := flowFixtureIndex(
		t, records, 2, "metrics.snapshot", "trigger", "shutdown",
	)

	flowFixtureSetField(
		t,
		records,
		final,
		"time",
		strconv.Quote(
			expected.ActiveTime.Add(2*time.Second).Format(time.RFC3339Nano),
		),
	)

	return records
}

func shutdownProbeTestCounters() ShutdownProbeCounters {
	return ShutdownProbeCounters{
		SentDatagrams:     1,
		ReceivedDatagrams: 1,
		SentBytes:         29,
		ReceivedBytes:     120,
	}
}

func TestEvaluateShutdownProbeValid(t *testing.T) {
	snapshot := hostEvidenceTestSnapshot(
		t,
		shutdownProbeTestFixture(t)...,
	)

	// Establish that the fixture also satisfies existing generic
	// runtime evidence verification.
	if _, err := verifyObservedHostEvidence(snapshot); err != nil {
		t.Fatalf("invalid generic evidence fixture: %v", err)
	}

	got, err := evaluateShutdownProbe(
		snapshot,
		shutdownProbeTestExpectation(),
	)
	if err != nil {
		t.Fatalf("evaluateShutdownProbe() failed: %v", err)
	}

	if got != shutdownProbeTestCounters() {
		t.Fatalf("unexpected shutdown counters: %+v", got)
	}
}

func TestEvaluateShutdownProbeInvalid(t *testing.T) {
	expected := shutdownProbeTestExpectation()

	tests := []string{
		"missing_baseline",
		"changed_baseline",
		"duplicate_baseline",
		"missing_active",
		"changed_active",
		"extra_request",
		"missing_tcp_closure",
		"missing_udp_closure",
		"extra_udp_closure",
		"tcp_before_shutdown",
		"udp_before_shutdown",
		"shutdown_before_active",
		"wrong_tcp_outcome",
		"wrong_udp_outcome",
		"zero_udp_bytes",
		"udp_counter_overflow",
		"udp_excess_received_datagrams",
		"wrong_final_tcp_requests",
		"wrong_final_udp_requests",
		"remaining_active_tcp",
		"remaining_active_udp",
		"historical_final_snapshot",
	}

	for _, name := range tests {
		t.Run(name, func(t *testing.T) {
			records := shutdownProbeTestFixture(t)

			baseline := flowFixtureIndex(
				t, records, 2,
				"metrics.snapshot", "trigger", "periodic",
			)

			active := baseline + 1

			shutdown := flowFixtureIndex(
				t, records, 0, "host.shutdown.requested", "", "",
			)

			tcp := shutdown + 1
			udp := shutdown + 2

			final := flowFixtureIndex(
				t, records, 2,
				"metrics.snapshot", "trigger", "shutdown",
			)

			switch name {
			case "missing_baseline":
				records = slices.Delete(records, baseline, baseline+1)

			case "changed_baseline":
				records[baseline] = shutdownProbeTestMetric(
					t, expected.BaselineTime, 0, 0, 1, 1,
				)

			case "duplicate_baseline":
				records = slices.Insert(records, baseline, records[baseline])

			case "missing_active":
				records = slices.Delete(records, active, active+1)

			case "changed_active":
				records[active] = shutdownProbeTestMetric(
					t, expected.ActiveTime, 1, 0, 3, 2,
				)

			case "extra_request":
				records = slices.Insert(
					records,
					active,
					shutdownProbeTestMetric(
						t, expected.ReadinessAcceptedAt, 1, 1, 4, 2,
					),
				)

			case "missing_tcp_closure":
				records = slices.Delete(records, tcp, tcp+1)

			case "missing_udp_closure":
				records = slices.Delete(records, udp, udp+1)

			case "extra_udp_closure":
				records = slices.Insert(records, udp, records[udp])

			case "tcp_before_shutdown":
				records[tcp], records[shutdown] =
					records[shutdown], records[tcp]

			case "udp_before_shutdown":
				records[udp], records[shutdown] =
					records[shutdown], records[udp]

			case "shutdown_before_active":
				records[active], records[shutdown] =
					records[shutdown], records[active]

			case "wrong_tcp_outcome":
				flowFixtureSetField(
					t, records, tcp, "outcome", `"success"`,
				)

			case "wrong_udp_outcome":
				flowFixtureSetField(
					t, records, udp, "outcome", `"idle_timeout"`,
				)

			case "zero_udp_bytes":
				flowFixtureSetField(
					t, records, udp, "received_bytes", "0",
				)

			case "udp_counter_overflow":
				flowFixtureSetField(
					t, records, udp, "sent_bytes", "9223372036854775808",
				)

			case "udp_excess_received_datagrams":
				flowFixtureSetField(
					t, records, udp, "received_datagrams", "2",
				)

			case "wrong_final_tcp_requests":
				flowFixtureSetMetric(
					t, records, 2, "flow.requests", "tcp", "", "", 4,
				)

			case "wrong_final_udp_requests":
				flowFixtureSetMetric(
					t, records, 2, "flow.requests", "udp", "", "", 3,
				)

			case "remaining_active_tcp":
				flowFixtureSetMetric(
					t, records, 2, "flow.active", "tcp", "", "", 1,
				)

			case "remaining_active_udp":
				flowFixtureSetMetric(
					t, records, 2, "flow.active", "udp", "", "", 1,
				)

			case "historical_final_snapshot":
				flowFixtureSetField(
					t,
					records,
					final,
					"time",
					strconv.Quote(
						expected.BaselineTime.Add(-time.Second).
							Format(time.RFC3339Nano),
					),
				)

			default:
				t.Fatal("unknown regression scenario")
			}

			got, err := evaluateShutdownProbe(
				hostEvidenceTestSnapshot(t, records...),
				expected,
			)

			if !errors.Is(err, errInvalidShutdownProbe) ||
				got != (ShutdownProbeCounters{}) {
				t.Fatalf("invalid shutdown probe: %+v, %v", got, err)
			}
		})
	}
}

func TestEvaluateShutdownProbeInvalidExpectation(t *testing.T) {
	snapshot := hostEvidenceTestSnapshot(
		t,
		shutdownProbeTestFixture(t)...,
	)

	tests := []func(*ShutdownExpectation){
		func(e *ShutdownExpectation) { e.InstanceID = "" },
		func(e *ShutdownExpectation) { e.VMID = "" },
		func(e *ShutdownExpectation) { e.RuntimeID = 1 },
		func(e *ShutdownExpectation) { e.BaselineTime = time.Time{} },
		func(e *ShutdownExpectation) { e.ActiveTime = e.BaselineTime },
		func(e *ShutdownExpectation) { e.ReadinessAcceptedAt = time.Time{} },
		func(e *ShutdownExpectation) { e.ReadinessAcceptedAt = e.ActiveTime },
		func(e *ShutdownExpectation) { e.UDPRequests = 0 },
		func(e *ShutdownExpectation) { e.TCPRequests = 9223372036854775807 },
		func(e *ShutdownExpectation) { e.UDPRequests = 9223372036854775807 },
	}

	for i, change := range tests {
		expected := shutdownProbeTestExpectation()
		change(&expected)

		got, err := evaluateShutdownProbe(snapshot, expected)

		if !errors.Is(err, errInvalidShutdownProbe) ||
			got != (ShutdownProbeCounters{}) {
			t.Fatalf("invalid expectation %d: %+v, %v", i, got, err)
		}
	}
}

func TestVerifyHostShutdownEvidenceValid(t *testing.T) {
	records := shutdownProbeTestFixture(t)
	directory := t.TempDir()

	consolePath, consoleDigest := writeHostVerificationFixture(
		t, directory, "console.jsonl", records,
	)

	filePath, fileDigest := writeHostVerificationFixture(
		t, directory, "file.jsonl", records,
	)

	verified, err := VerifyHostShutdownEvidence(
		consolePath,
		filePath,
		shutdownProbeTestExpectation(),
	)

	if err != nil {
		t.Fatalf("VerifyHostShutdownEvidence() failed: %v", err)
	}

	host := verified.HostEvidence()

	if host.InstanceID() != testHostInstanceID ||
		host.VMID() != testHostVMID ||
		host.RuntimeCount() != 2 ||
		host.ConsoleDigest() != consoleDigest ||
		host.FileDigest() != fileDigest {
		t.Fatal("qualified host evidence was not preserved")
	}

	if verified.ProbeCounters() != shutdownProbeTestCounters() {
		t.Fatal("qualified shutdown probe counters were not preserved")
	}
}

func TestVerifyHostShutdownEvidenceIndependentSinks(t *testing.T) {
	expected := shutdownProbeTestExpectation()
	consoleRecords := shutdownProbeTestFixture(t)
	fileRecords := slices.Clone(consoleRecords)

	baseline := flowFixtureIndex(
		t, fileRecords, 2,
		"metrics.snapshot", "trigger", "periodic",
	)

	// Generic sink equivalence excludes top-level timestamps.
	// Shutdown verification must additionally establish the
	// exact previously qualified active observation in each sink.
	flowFixtureSetField(
		t,
		fileRecords,
		baseline+1,
		"time",
		strconv.Quote(
			expected.ActiveTime.Add(time.Nanosecond).
				Format(time.RFC3339Nano),
		),
	)

	directory := t.TempDir()

	consolePath, _ := writeHostVerificationFixture(
		t, directory, "console.jsonl", consoleRecords,
	)

	filePath, _ := writeHostVerificationFixture(
		t, directory, "file.jsonl", fileRecords,
	)

	if _, err := VerifyHostEvidence(consolePath, filePath); err != nil {
		t.Fatalf("invalid generic sink equivalence fixture: %v", err)
	}

	verified, err := VerifyHostShutdownEvidence(
		consolePath,
		filePath,
		expected,
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("uncorrelated file shutdown evidence accepted")
	}
}

func TestVerifyHostShutdownEvidenceIdenticalSource(t *testing.T) {
	path, _ := writeHostVerificationFixture(
		t,
		t.TempDir(),
		"console.jsonl",
		shutdownProbeTestFixture(t),
	)

	verified, err := VerifyHostShutdownEvidence(
		path,
		path,
		shutdownProbeTestExpectation(),
	)

	if err == nil || verified != (VerifiedHostShutdownEvidence{}) {
		t.Fatal("identical shutdown evidence source accepted")
	}
}
