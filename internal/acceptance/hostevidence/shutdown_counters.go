package hostevidence

import "github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"

type shutdownProbeMetric struct {
	tcpActive   uint64
	udpActive   uint64
	tcpRequests uint64
	udpRequests uint64
}

func (m shutdownProbeMetric) inactive() bool {
	return m.tcpActive == 0 && m.udpActive == 0
}

func (m shutdownProbeMetric) active() bool {
	return m.tcpActive == 1 && m.udpActive == 1
}

func (m shutdownProbeMetric) incremented(expected ShutdownExpectation) bool {
	return m.tcpRequests == expected.TCPRequests+1 &&
		m.udpRequests == expected.UDPRequests+1
}

func readShutdownProbeMetric(
	record evidence.Record,
) (shutdownProbeMetric, error) {
	snapshot, err := readFinalMetricSnapshot(record)
	if err != nil {
		return shutdownProbeMetric{}, errInvalidShutdownProbe
	}

	var result shutdownProbeMetric

	fields := []struct {
		name      string
		protocol  string
		monotonic bool
		target    *uint64
	}{
		{"flow.active", "tcp", false, &result.tcpActive},
		{"flow.active", "udp", false, &result.udpActive},
		{"flow.requests", "tcp", true, &result.tcpRequests},
		{"flow.requests", "udp", true, &result.udpRequests},
	}

	for _, field := range fields {
		value, err := snapshot.sum(
			field.name,
			field.protocol,
			"",
			"",
			field.monotonic,
		)

		if err != nil || value > maxShutdownProbeCounter {
			return shutdownProbeMetric{}, errInvalidShutdownProbe
		}

		*field.target = value
	}

	return result, nil
}

func readShutdownProbeCounters(
	record evidence.Record,
) (ShutdownProbeCounters, error) {
	var result ShutdownProbeCounters

	fields := []struct {
		name   string
		target *uint64
	}{
		{"sent_datagrams", &result.SentDatagrams},
		{"received_datagrams", &result.ReceivedDatagrams},
		{"sent_bytes", &result.SentBytes},
		{"received_bytes", &result.ReceivedBytes},
	}

	for _, field := range fields {
		value, ok := record.Uint64(field.name)

		if !ok || value == 0 || value > maxShutdownProbeCounter {
			return ShutdownProbeCounters{}, errInvalidShutdownProbe
		}

		*field.target = value
	}

	if result.ReceivedDatagrams > result.SentDatagrams {
		return ShutdownProbeCounters{}, errInvalidShutdownProbe
	}

	return result, nil
}
