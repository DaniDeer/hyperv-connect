package hostevidence

import (
	"fmt"
	"strings"
)

func hostEvidenceTestRuntimeRecord(
	runtimeID uint64,
	message string,
	fields string,
) string {
	scope := fmt.Sprintf(
		`,"vm.id":%q,"runtime.id":%d`,
		testHostVMID,
		runtimeID,
	)

	return hostEvidenceTestRecord(message, "INFO", scope+fields)
}

func hostEvidenceTestMetric(
	name string,
	protocol string,
	value uint64,
	dimension string,
	dimensionValue string,
	monotonic bool,
) string {
	attributes := fmt.Sprintf(`"protocol":%q`, protocol)

	if dimension != "" {
		attributes += fmt.Sprintf(
			`,%q:%q`,
			dimension,
			dimensionValue,
		)
	}

	return fmt.Sprintf(
		`{"name":%q,"type":"sum","temporality":"cumulative","monotonic":%t,"attributes":{%s},"value":%d}`,
		"hyperv_connect."+name,
		monotonic,
		attributes,
		value,
	)
}

func hostEvidenceTestMetricEvent(
	runtimeID uint64,
	trigger string,
	metrics ...string,
) string {
	return hostEvidenceTestRuntimeRecord(
		runtimeID,
		"metrics.snapshot",
		fmt.Sprintf(
			`,"component":"observability","trigger":%q,"snapshot":{"schemaVersion":1,"service":"hyperv-connect","metrics":[%s]}`,
			trigger,
			strings.Join(metrics, ","),
		),
	)
}

func hostEvidenceTestRuntimeFixture(
	runtimeID uint64,
	final bool,
) []string {
	event := func(message, fields string) string {
		return hostEvidenceTestRuntimeRecord(runtimeID, message, fields)
	}

	records := []string{
		event("vm.connected", ""),
		event("network.ipv4.gateway.enabled", ""),
		event("dns.resolver.configured", `,"mode":"host"`),
	}

	services := []string{
		`,"service.kind":"dhcp","protocol":"udp"`,
		`,"service.kind":"dns","protocol":"udp"`,
		`,"service.kind":"dns","protocol":"tcp"`,
		`,"service.kind":"http","protocol":"tcp"`,
		`,"service.kind":"udp","protocol":"udp"`,
	}

	for _, service := range services {
		records = append(
			records,
			event("service.started", service+`,"component":"gateway.service"`),
		)
	}

	records = append(
		records,
		event("runtime.started", ""),
		event("runtime.transport.established", ""),
	)

	for i := 0; i < 2; i++ {
		records = append(
			records,
			event(
				"flow.closed",
				`,"component":"forwarder","protocol":"tcp","mode":"authorized external test","outcome":"success","sent_bytes":0,"received_bytes":0`,
			),
		)
	}

	datagrams := uint64(3)
	udpOutcome := "idle_timeout"
	transportReason := "peer_eof"

	if final {
		datagrams = 1
		udpOutcome = "cancelled"
		transportReason = "shutdown_closed"

		records = append(
			records,
			hostEvidenceTestMetricEvent(
				runtimeID,
				"periodic",
				hostEvidenceTestMetric("flow.active", "udp", 1, "", "", false),
			),
			hostEvidenceTestRecord("host.shutdown.requested", "INFO", ""),
		)
	} else {
		for _, protocol := range []string{"tcp", "udp"} {
			records = append(
				records,
				event(
					"flow.rejected",
					fmt.Sprintf(
						`,"component":"forwarder","protocol":%q,"reason":"policy"`,
						protocol,
					),
				),
			)
		}
	}

	records = append(
		records,
		event(
			"flow.closed",
			fmt.Sprintf(
				`,"component":"forwarder","protocol":"udp","mode":"authorized external test","outcome":%q,"sent_datagrams":%d,"received_datagrams":%d,"sent_bytes":%d,"received_bytes":%d`,
				udpOutcome,
				datagrams,
				datagrams,
				29*datagrams,
				120*datagrams,
			),
		),
		event(
			"runtime.transport.ended",
			fmt.Sprintf(
				`,"outcome":"interrupted","reason":%q`,
				transportReason,
			),
		),
		event("runtime.stopping", `,"active_handlers":1`),
	)

	steps := []string{
		"close transport",
		"stop internal services",
		"drain admitted handlers",
		"drain service workers",
		"destroy network stack",
	}

	for _, step := range steps {
		field := fmt.Sprintf(`,"step":%q`, step)

		records = append(
			records,
			event("runtime.shutdown.step.started", field),
		)

		if step == "stop internal services" {
			for _, service := range services {
				records = append(
					records,
					event("service.stopped", service+`,"component":"gateway.service"`),
				)
			}
		}

		records = append(
			records,
			event("runtime.shutdown.step.completed", field+`,"duration_ns":100`),
		)
	}

	metrics := []string{
		hostEvidenceTestMetric("flow.active", "tcp", 0, "", "", false),
		hostEvidenceTestMetric("flow.active", "udp", 0, "", "", false),
		hostEvidenceTestMetric("flow.completed", "tcp", 2, "outcome", "success", true),
		hostEvidenceTestMetric("flow.completed", "udp", 1, "outcome", udpOutcome, true),
		hostEvidenceTestMetric("flow.datagrams", "udp", datagrams, "direction", "outbound", true),
		hostEvidenceTestMetric("flow.datagrams", "udp", datagrams, "direction", "inbound", true),
		hostEvidenceTestMetric("flow.bytes", "udp", 29*datagrams, "direction", "outbound", true),
		hostEvidenceTestMetric("flow.bytes", "udp", 120*datagrams, "direction", "inbound", true),
	}

	if !final {
		for _, protocol := range []string{"tcp", "udp"} {
			metrics = append(
				metrics,
				hostEvidenceTestMetric(
					"flow.rejections", protocol, 1, "reason", "policy", true,
				),
			)
		}
	}

	records = append(
		records,
		hostEvidenceTestMetricEvent(runtimeID, "shutdown", metrics...),
		event("runtime.stopped", `,"active_handlers":0,"duration_ns":1000`),
		event("runtime.cleanup.completed", ""),
	)

	return records
}

func hostEvidenceTestLifecycleFixture() []string {
	records := []string{
		hostEvidenceTestRecord(
			"host.started",
			"INFO",
			`,"configuration.mode":"declarative","forwarding.mode":"authorized external test","authorized_vms":1,"external_tcp.enabled":true,"external_udp.enabled":true`,
		),
	}

	records = append(
		records,
		hostEvidenceTestRuntimeFixture(1, false)...,
	)

	records = append(
		records,
		hostEvidenceTestRuntimeFixture(2, true)...,
	)

	return append(
		records,
		hostEvidenceTestRecord("host.stopped", "INFO", ""),
	)
}
