package host

import "time"

type hostCapacityProgress struct {
	baseline     hostCapacityBaseline
	baselineSeen bool
	lastIdle     time.Time

	tcpRejections int
	udpRejections int
	tcpSuccesses  int

	tcpRejectionTime time.Time
	udpRejectionTime time.Time
	saturationTime   time.Time
	firstTCPSuccess  time.Time
	secondTCPSuccess time.Time
	releaseTime      time.Time

	udpExpired    bool
	udpReadmitted bool

	activeTime        time.Time
	firstCancellation time.Time
	cancelledTCP      bool
	cancelledUDP      bool
}

func (p *hostCapacityProgress) observe(
	observation hostCapacityObservation,
) error {
	if observation.runtimeID != p.baseline.runtimeID {
		return nil
	}

	if observation.instanceID != p.baseline.instanceID ||
		observation.vmID != p.baseline.vmID {
		return errInvalidHostCapacityEvidence
	}

	if observation.message == "flow.closed" {
		p.observeCancellation(observation)

		if !p.baselineSeen &&
			observation.protocol == "udp" &&
			observation.detail == "idle_timeout" {
			p.lastIdle = observation.timestamp
		}
	}

	if observation.periodic &&
		observation.timestamp.Equal(p.baseline.timestamp) {
		return p.observeBaseline(observation)
	}

	if !observation.timestamp.After(p.baseline.timestamp) {
		return nil
	}

	if !p.baselineSeen {
		return errInvalidHostCapacityEvidence
	}

	switch observation.message {
	case "flow.closed":
		return p.observeClosed(observation)
	case "flow.rejected":
		return p.observeRejected(observation)
	case "metrics.snapshot":
		if observation.periodic {
			p.observeMetrics(observation)
		}
	}

	return nil
}

func (p *hostCapacityProgress) observeBaseline(
	observation hostCapacityObservation,
) error {
	if p.baselineSeen ||
		p.lastIdle.IsZero() ||
		!observation.timestamp.After(p.lastIdle) ||
		observation.counters != p.baseline.counters {
		return errInvalidHostCapacityEvidence
	}

	p.baselineSeen = true

	return nil
}

func (p *hostCapacityProgress) observeClosed(
	observation hostCapacityObservation,
) error {
	if observation.protocol == "udp" &&
		observation.detail == "idle_timeout" {
		p.udpExpired = true
	}

	if observation.protocol != "tcp" ||
		observation.detail != "success" {
		return nil
	}

	p.tcpSuccesses++

	switch p.tcpSuccesses {
	case 1:
		p.firstTCPSuccess = observation.timestamp

		if !p.saturationTime.IsZero() &&
			!observation.timestamp.After(p.saturationTime) {
			return errInvalidHostCapacityEvidence
		}
	case 2:
		if !observation.timestamp.After(p.firstTCPSuccess) {
			return errInvalidHostCapacityEvidence
		}

		p.secondTCPSuccess = observation.timestamp
	default:
		return errInvalidHostCapacityEvidence
	}

	return nil
}

func (p *hostCapacityProgress) observeRejected(
	observation hostCapacityObservation,
) error {
	if observation.protocol == "tcp" &&
		observation.detail == "policy" {
		return errInvalidHostCapacityEvidence
	}

	if observation.detail != "capacity" {
		return nil
	}

	switch observation.protocol {
	case "tcp":
		p.tcpRejections++

		if p.tcpSuccesses >= 2 ||
			p.tcpRejections > hostTCPAdmissionMaxAttempts ||
			(p.saturationTime.IsZero() && p.tcpRejections > 1) {
			return errInvalidHostCapacityEvidence
		}

		p.tcpRejectionTime = observation.timestamp
	case "udp":
		p.udpRejections++

		if p.udpRejections > 1 || !p.saturationTime.IsZero() {
			return errInvalidHostCapacityEvidence
		}

		p.udpRejectionTime = observation.timestamp
	}

	return nil
}

func (p *hostCapacityProgress) observeMetrics(
	observation hostCapacityObservation,
) {
	if p.saturationMatches(observation) {
		p.saturationTime = observation.timestamp
	}

	if observation.counters.udpRequests >=
		p.baseline.counters.udpRequests+3 {
		p.udpReadmitted = true
	}

	if p.releaseMatches(observation) {
		p.releaseTime = observation.timestamp
	}

	if !p.releaseTime.IsZero() &&
		observation.timestamp.After(p.releaseTime) &&
		observation.counters.tcpActive == 1 &&
		observation.counters.udpActive == 1 &&
		p.firstCancellation.IsZero() {
		p.activeTime = observation.timestamp
	}
}

func (p *hostCapacityProgress) saturationMatches(
	observation hostCapacityObservation,
) bool {
	counters := observation.counters
	base := p.baseline.counters

	return p.tcpSuccesses == 0 &&
		p.tcpRejections == 1 &&
		p.udpRejections == 1 &&
		!p.tcpRejectionTime.After(observation.timestamp) &&
		!p.udpRejectionTime.After(observation.timestamp) &&
		counters.tcpActive == 1 &&
		counters.udpActive == 1 &&
		counters.tcpRequests == base.tcpRequests+2 &&
		counters.udpRequests == base.udpRequests+2 &&
		counters.tcpRejected == base.tcpRejected+1 &&
		counters.udpRejected == base.udpRejected+1
}

func (p *hostCapacityProgress) releaseMatches(
	observation hostCapacityObservation,
) bool {
	if p.saturationTime.IsZero() ||
		p.tcpSuccesses != 2 ||
		p.tcpRejections < 1 ||
		!observation.timestamp.After(p.secondTCPSuccess) {
		return false
	}

	retries := uint64(p.tcpRejections - 1)
	counters := observation.counters
	base := p.baseline.counters

	return counters.tcpActive == 0 &&
		counters.tcpRequests == base.tcpRequests+3+retries &&
		counters.tcpRejected == base.tcpRejected+1+retries
}

func (p *hostCapacityProgress) readmissionReady() bool {
	return !p.saturationTime.IsZero() &&
		p.tcpSuccesses == 2 &&
		p.udpRejections == 1 &&
		p.udpExpired &&
		p.udpReadmitted &&
		!p.releaseTime.IsZero()
}

func (p *hostCapacityProgress) observeCancellation(
	observation hostCapacityObservation,
) {
	if observation.detail != "cancelled" {
		return
	}

	switch observation.protocol {
	case "tcp":
		p.cancelledTCP = true
	case "udp":
		p.cancelledUDP = true
	default:
		return
	}

	if p.firstCancellation.IsZero() ||
		observation.timestamp.Before(p.firstCancellation) {
		p.firstCancellation = observation.timestamp
	}
}

func (p *hostCapacityProgress) recoveryReady() bool {
	if !p.cancelledTCP ||
		!p.cancelledUDP ||
		p.activeTime.IsZero() ||
		!p.activeTime.After(p.releaseTime) ||
		p.firstCancellation.IsZero() {
		return false
	}

	age := p.firstCancellation.Sub(p.activeTime)

	return age >= 0 && age <= hostMetricFreshness
}
