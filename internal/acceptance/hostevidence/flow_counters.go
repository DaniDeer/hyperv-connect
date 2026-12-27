package hostevidence

import "math"

// runtimeFlowEvidence contains the bounded observations required
// to reconcile one runtime's final cumulative metric snapshot.
type runtimeFlowEvidence struct {
	id                uint64
	established       bool
	final             bool
	periodicActiveUDP bool

	tcpSuccess     uint64
	tcpPolicy      uint64
	udpPolicy      uint64
	udpIdle        uint64
	udpCancelled   uint64
	udpTransferred bool

	udpSentDatagrams     uint64
	udpReceivedDatagrams uint64
	udpSentBytes         uint64
	udpReceivedBytes     uint64
}

func (r *runtimeFlowEvidence) observeFlow(
	record hostRecord,
	shutdownRequested bool,
) error {
	if !r.established || r.final {
		return errInvalidHostFlowEvidence
	}

	component, ok := record.record.String("component")
	if !ok || component != "forwarder" {
		return errInvalidHostFlowEvidence
	}

	protocol, ok := record.record.String("protocol")
	if !ok || (protocol != "tcp" && protocol != "udp") {
		return errInvalidHostFlowEvidence
	}

	if record.message == "flow.rejected" {
		r.observeRejection(record, protocol)
		return nil
	}

	mode, ok := record.record.String("mode")
	if !ok || mode != "authorized external test" {
		return errInvalidHostFlowEvidence
	}

	outcome, ok := record.record.String("outcome")
	if !ok || (outcome != "success" &&
		outcome != "cancelled" &&
		outcome != "idle_timeout") {
		return errInvalidHostFlowEvidence
	}

	if protocol == "tcp" {
		if outcome == "success" {
			r.tcpSuccess++
		}

		return nil
	}

	return r.observeUDPTransfer(record, outcome, shutdownRequested)
}

func (r *runtimeFlowEvidence) observeRejection(
	record hostRecord,
	protocol string,
) {
	reason, ok := record.record.String("reason")
	if !ok || reason != "policy" {
		return
	}

	if protocol == "tcp" {
		r.tcpPolicy++
	} else {
		r.udpPolicy++
	}
}

func (r *runtimeFlowEvidence) observeUDPTransfer(
	record hostRecord,
	outcome string,
	shutdownRequested bool,
) error {
	fields := [...]string{
		"sent_datagrams",
		"received_datagrams",
		"sent_bytes",
		"received_bytes",
	}

	var values [len(fields)]uint64

	for i, field := range fields {
		value, ok := record.record.Uint64(field)
		if !ok || value == 0 {
			// Only complete bidirectional observations contribute
			// to the required UDP transfer evidence.
			return nil
		}

		values[i] = value
	}

	totals := [...]*uint64{
		&r.udpSentDatagrams,
		&r.udpReceivedDatagrams,
		&r.udpSentBytes,
		&r.udpReceivedBytes,
	}

	for i, value := range values {
		if value > math.MaxUint64-*totals[i] {
			return errInvalidHostFlowEvidence
		}

		*totals[i] += value
	}

	r.udpTransferred = true

	if outcome == "idle_timeout" &&
		values[0] >= 3 && values[1] >= 3 {
		r.udpIdle++
	}

	if outcome == "cancelled" && shutdownRequested {
		r.udpCancelled++
	}

	return nil
}

// reconcile requires the final cumulative metrics to account for
// all qualifying flow observations and report no remaining flows.
func (r *runtimeFlowEvidence) reconcile(
	snapshot finalMetricSnapshot,
) error {
	if r.tcpSuccess < 2 || !r.udpTransferred {
		return errInvalidHostFlowEvidence
	}

	if err := r.reconcileTransfers(snapshot); err != nil {
		return err
	}

	for _, protocol := range []string{"tcp", "udp"} {
		active, err := snapshot.sum(
			"flow.active", protocol, "", "", false,
		)
		if err != nil || active != 0 {
			return errInvalidHostFlowEvidence
		}
	}

	if r.id == 1 {
		return r.reconcileInitial(snapshot)
	}

	return r.reconcileShutdown(snapshot)
}

type requiredFlowMetric struct {
	metric         string
	protocol       string
	dimension      string
	dimensionValue string
	minimum        uint64
}

func reconcileRequiredFlowMetrics(
	snapshot finalMetricSnapshot,
	requirements []requiredFlowMetric,
) error {
	for _, requirement := range requirements {
		value, err := snapshot.sum(
			requirement.metric,
			requirement.protocol,
			requirement.dimension,
			requirement.dimensionValue,
			true,
		)
		if err != nil || value < requirement.minimum {
			return errInvalidHostFlowEvidence
		}
	}

	return nil
}

func (r *runtimeFlowEvidence) reconcileTransfers(
	snapshot finalMetricSnapshot,
) error {
	return reconcileRequiredFlowMetrics(
		snapshot,
		[]requiredFlowMetric{
			{
				"flow.completed", "tcp",
				"outcome", "success", r.tcpSuccess,
			},
			{
				"flow.datagrams", "udp",
				"direction", "outbound", r.udpSentDatagrams,
			},
			{
				"flow.datagrams", "udp",
				"direction", "inbound", r.udpReceivedDatagrams,
			},
			{
				"flow.bytes", "udp",
				"direction", "outbound", r.udpSentBytes,
			},
			{
				"flow.bytes", "udp",
				"direction", "inbound", r.udpReceivedBytes,
			},
		},
	)
}

func (r *runtimeFlowEvidence) reconcileInitial(
	snapshot finalMetricSnapshot,
) error {
	if r.tcpPolicy == 0 || r.udpPolicy == 0 || r.udpIdle == 0 {
		return errInvalidHostFlowEvidence
	}

	return reconcileRequiredFlowMetrics(
		snapshot,
		[]requiredFlowMetric{
			{
				"flow.rejections", "tcp",
				"reason", "policy", r.tcpPolicy,
			},
			{
				"flow.rejections", "udp",
				"reason", "policy", r.udpPolicy,
			},
			{
				"flow.completed", "udp",
				"outcome", "idle_timeout", r.udpIdle,
			},
		},
	)
}

func (r *runtimeFlowEvidence) reconcileShutdown(
	snapshot finalMetricSnapshot,
) error {
	if !r.periodicActiveUDP || r.udpCancelled == 0 {
		return errInvalidHostFlowEvidence
	}

	return reconcileRequiredFlowMetrics(
		snapshot,
		[]requiredFlowMetric{
			{
				"flow.completed", "udp",
				"outcome", "cancelled", r.udpCancelled,
			},
		},
	)
}
