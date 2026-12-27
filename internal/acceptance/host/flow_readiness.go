package host

import (
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const hostTCPAdmissionMaxAttempts = 8

var errInvalidHostFlowEvidence = errors.New(
	"host readiness: invalid flow evidence",
)

type hostFlowReadiness struct {
	lifecycle hostLifecycle
	initial   bool
	recovered bool
}

type hostFlowCounters struct {
	tcpSuccess      int
	udpIdle         int
	tcpPolicy       int
	udpPolicy       int
	tcpCapacity     int
	lateTCPCapacity bool
}

func evaluateHostFlowReadiness(
	snapshot evidence.Snapshot,
	requireCapacity bool,
) (hostFlowReadiness, error) {
	var (
		result    hostFlowReadiness
		initial   hostFlowCounters
		recovered hostFlowCounters
	)

	err := snapshot.VisitRecords(func(record evidence.Record) error {
		if err := result.lifecycle.observeRecord(record); err != nil {
			return err
		}

		message, ok := record.String("msg")
		if !ok ||
			(message != "flow.closed" && message != "flow.rejected") {
			return nil
		}

		if err := validateHostFlowIdentity(
			result.lifecycle,
			record,
		); err != nil {
			return err
		}

		switch result.lifecycle.phase {
		case hostLifecycleRuntimeReady:
			return initial.observe(record, message, 3)

		case hostLifecycleRecovered:
			return recovered.observe(record, message, 1)

		default:
			return errInvalidHostFlowEvidence
		}
	})
	if err != nil {
		return hostFlowReadiness{}, err
	}

	result.initial = initial.initialReady(requireCapacity)

	result.recovered =
		result.lifecycle.phase == hostLifecycleRecovered &&
			recovered.recoveredReady(requireCapacity)

	return result, nil
}

func validateHostFlowIdentity(
	lifecycle hostLifecycle,
	record evidence.Record,
) error {
	service, ok := record.String("service.name")
	if !ok || service != "hyperv-connect" {
		return errInvalidHostFlowEvidence
	}

	instance, ok := record.String("service.instance.id")
	if !ok || instance == "" || instance != lifecycle.instanceID {
		return errInvalidHostFlowEvidence
	}

	vmID, ok := record.String("vm.id")
	if !ok || vmID == "" || vmID != lifecycle.vmID {
		return errInvalidHostFlowEvidence
	}

	runtimeID, ok := record.Uint64("runtime.id")
	if !ok || runtimeID == 0 || runtimeID != lifecycle.runtimeID {
		return errInvalidHostFlowEvidence
	}

	return nil
}

func (c *hostFlowCounters) observe(
	record evidence.Record,
	message string,
	minimumDatagrams uint64,
) error {
	protocol, ok := record.String("protocol")
	if !ok || protocol == "" {
		return errInvalidHostFlowEvidence
	}

	switch message {
	case "flow.closed":
		return c.observeClosed(
			record,
			protocol,
			minimumDatagrams,
		)

	case "flow.rejected":
		return c.observeRejected(record, protocol)

	default:
		return errInvalidHostFlowEvidence
	}
}

func (c *hostFlowCounters) observeClosed(
	record evidence.Record,
	protocol string,
	minimumDatagrams uint64,
) error {
	outcome, ok := record.String("outcome")
	if !ok || outcome == "" {
		return errInvalidHostFlowEvidence
	}

	switch {
	case protocol == "tcp" && outcome == "success":
		c.tcpSuccess++

	case protocol == "udp" && outcome == "idle_timeout":
		sent, ok := record.Uint64("sent_datagrams")
		if !ok {
			return errInvalidHostFlowEvidence
		}

		received, ok := record.Uint64("received_datagrams")
		if !ok {
			return errInvalidHostFlowEvidence
		}

		if sent >= minimumDatagrams &&
			received >= minimumDatagrams {
			c.udpIdle++
		}
	}

	return nil
}

func (c *hostFlowCounters) observeRejected(
	record evidence.Record,
	protocol string,
) error {
	reason, ok := record.String("reason")
	if !ok || reason == "" {
		return errInvalidHostFlowEvidence
	}

	switch {
	case protocol == "tcp" && reason == "policy":
		c.tcpPolicy++

	case protocol == "udp" && reason == "policy":
		c.udpPolicy++

	case protocol == "tcp" && reason == "capacity":
		c.tcpCapacity++

		if c.tcpSuccess >= 2 {
			c.lateTCPCapacity = true
		}
	}

	return nil
}

func (c hostFlowCounters) initialReady(
	requireCapacity bool,
) bool {
	if c.tcpSuccess < 2 ||
		c.udpIdle < 1 ||
		c.tcpPolicy != 1 ||
		c.udpPolicy != 1 {
		return false
	}

	if requireCapacity {
		return c.capacityFlowReady()
	}

	return c.tcpCapacity == 0
}

func (c hostFlowCounters) recoveredReady(
	requireCapacity bool,
) bool {
	if c.tcpSuccess < 2 || c.udpIdle < 1 {
		return false
	}

	if requireCapacity {
		return c.tcpPolicy == 0 &&
			c.capacityFlowReady()
	}

	return c.tcpCapacity == 0
}

func (c hostFlowCounters) capacityFlowReady() bool {
	return c.tcpSuccess == 2 &&
		c.tcpCapacity < hostTCPAdmissionMaxAttempts &&
		!c.lateTCPCapacity
}
