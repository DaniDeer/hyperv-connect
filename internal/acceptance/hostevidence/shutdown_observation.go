package hostevidence

import "time"

type shutdownProbeObservation struct {
	expected ShutdownExpectation

	runtimeStarted bool
	baseline       bool
	active         bool
	requested      bool
	tcpClosed      bool
	udpClosed      bool
	final          bool

	lastPeriodic time.Time
	tcpRequests  uint64
	udpRequests  uint64

	counters ShutdownProbeCounters
}

func (o *shutdownProbeObservation) complete() bool {
	return o.runtimeStarted &&
		o.baseline &&
		o.active &&
		o.requested &&
		o.tcpClosed &&
		o.udpClosed &&
		o.final
}

func (o *shutdownProbeObservation) observe(record hostRecord) error {
	if record.instanceID != o.expected.InstanceID ||
		(record.vmID != "" && record.vmID != o.expected.VMID) {
		return errInvalidShutdownProbe
	}

	if record.message == "host.shutdown.requested" {
		if !o.active || o.requested || o.final {
			return errInvalidShutdownProbe
		}

		o.requested = true

		return nil
	}

	if record.runtimeID != o.expected.RuntimeID {
		return nil
	}

	switch record.message {
	case "runtime.started":
		if o.runtimeStarted || o.requested || o.final {
			return errInvalidShutdownProbe
		}

		o.runtimeStarted = true

	case "metrics.snapshot":
		return o.observeMetrics(record)

	case "flow.closed":
		if o.baseline {
			return o.observeClosure(record)
		}
	}

	return nil
}

func (o *shutdownProbeObservation) observeMetrics(record hostRecord) error {
	trigger, ok := record.record.String("trigger")
	if !ok || o.final {
		return errInvalidShutdownProbe
	}

	switch trigger {
	case "periodic":
		if !o.runtimeStarted {
			if record.timestamp.Equal(o.expected.BaselineTime) ||
				record.timestamp.Equal(o.expected.ActiveTime) {
				return errInvalidShutdownProbe
			}

			return nil
		}

		return o.observePeriodic(record)

	case "shutdown":
		return o.observeFinal(record)

	default:
		return nil
	}
}

func (o *shutdownProbeObservation) observePeriodic(record hostRecord) error {
	if !o.lastPeriodic.IsZero() &&
		!record.timestamp.After(o.lastPeriodic) {
		return errInvalidShutdownProbe
	}

	metric, err := readShutdownProbeMetric(record.record)
	if err != nil {
		return err
	}

	o.lastPeriodic = record.timestamp

	if record.timestamp.Before(o.expected.BaselineTime) {
		return nil
	}

	if record.timestamp.Equal(o.expected.BaselineTime) {
		return o.observeBaseline(metric)
	}

	if !o.baseline ||
		metric.tcpRequests < o.tcpRequests ||
		metric.udpRequests < o.udpRequests ||
		metric.tcpRequests > o.expected.TCPRequests+1 ||
		metric.udpRequests > o.expected.UDPRequests+1 {
		return errInvalidShutdownProbe
	}

	o.tcpRequests = metric.tcpRequests
	o.udpRequests = metric.udpRequests

	if record.timestamp.Equal(o.expected.ActiveTime) {
		if o.active ||
			o.requested ||
			!metric.active() ||
			!metric.incremented(o.expected) {
			return errInvalidShutdownProbe
		}

		o.active = true

		return nil
	}

	if record.timestamp.After(o.expected.ActiveTime) && !o.active {
		return errInvalidShutdownProbe
	}

	// Once qualified, the shutdown probes must remain active until
	// the shutdown request is observed.
	if o.active && !o.requested && !metric.active() {
		return errInvalidShutdownProbe
	}

	return nil
}

func (o *shutdownProbeObservation) observeBaseline(
	metric shutdownProbeMetric,
) error {
	if o.baseline ||
		o.requested ||
		!metric.inactive() ||
		metric.tcpRequests != o.expected.TCPRequests ||
		metric.udpRequests != o.expected.UDPRequests {
		return errInvalidShutdownProbe
	}

	o.baseline = true

	return nil
}

func (o *shutdownProbeObservation) observeClosure(record hostRecord) error {
	if !o.active || !o.requested || o.final {
		return errInvalidShutdownProbe
	}

	component, _ := record.record.String("component")
	mode, _ := record.record.String("mode")
	outcome, _ := record.record.String("outcome")

	if component != "forwarder" ||
		mode != "authorized external test" ||
		outcome != "cancelled" {
		return errInvalidShutdownProbe
	}

	protocol, _ := record.record.String("protocol")

	switch protocol {
	case "tcp":
		if o.tcpClosed {
			return errInvalidShutdownProbe
		}

		o.tcpClosed = true

	case "udp":
		if o.udpClosed {
			return errInvalidShutdownProbe
		}

		counters, err := readShutdownProbeCounters(record.record)
		if err != nil {
			return err
		}

		o.counters = counters
		o.udpClosed = true

	default:
		return errInvalidShutdownProbe
	}

	return nil
}

func (o *shutdownProbeObservation) observeFinal(record hostRecord) error {
	if !o.requested ||
		!o.tcpClosed ||
		!o.udpClosed ||
		o.final ||
		record.timestamp.Before(o.expected.ActiveTime) ||
		record.timestamp.Before(o.lastPeriodic) {
		return errInvalidShutdownProbe
	}

	metric, err := readShutdownProbeMetric(record.record)
	if err != nil {
		return err
	}

	if !metric.inactive() || !metric.incremented(o.expected) {
		return errInvalidShutdownProbe
	}

	o.final = true

	return nil
}
