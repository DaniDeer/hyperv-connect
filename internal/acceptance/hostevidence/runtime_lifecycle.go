package hostevidence

type runtimeLifecyclePhase uint8

const (
	runtimeInitializing runtimeLifecyclePhase = iota
	runtimeStarted
	runtimeTransportEstablished
	runtimeTransportEnded
	runtimeStopping
	runtimeFinalSnapshot
	runtimeStopped
)

type runtimeLifecycleState struct {
	id    uint64
	phase runtimeLifecyclePhase

	gatewayConfigured  bool
	resolverConfigured bool

	servicesStarted runtimeServiceMask
	servicesStopped runtimeServiceMask

	shutdownEvents int
}

func (s *runtimeLifecycleState) observe(
	record hostRecord,
	shutdownRequested bool,
) error {
	switch record.message {
	case "network.ipv4.gateway.enabled":
		if s.phase != runtimeInitializing || s.gatewayConfigured {
			return errInvalidHostLifecycle
		}

		s.gatewayConfigured = true

	case "dns.resolver.configured":
		mode, _ := record.record.String("mode")

		if s.phase != runtimeInitializing ||
			s.resolverConfigured ||
			mode != "host" {
			return errInvalidHostLifecycle
		}

		s.resolverConfigured = true

	case "service.started", "service.stopped":
		return s.observeService(record)

	case "runtime.started":
		if s.phase != runtimeInitializing ||
			!s.gatewayConfigured ||
			!s.resolverConfigured ||
			s.servicesStarted != allRuntimeServices {
			return errInvalidHostLifecycle
		}

		s.phase = runtimeStarted

	case "runtime.transport.established":
		if s.phase != runtimeStarted {
			return errInvalidHostLifecycle
		}

		s.phase = runtimeTransportEstablished

	case "runtime.transport.ended":
		return s.observeTransportEnd(record, shutdownRequested)

	case "runtime.stopping":
		if s.phase != runtimeTransportEnded {
			return errInvalidHostLifecycle
		}

		if _, ok := record.record.Uint64("active_handlers"); !ok {
			return errInvalidHostLifecycle
		}

		s.phase = runtimeStopping

	case "runtime.shutdown.step.started", "runtime.shutdown.step.completed":
		return s.observeShutdownStep(record)

	case "metrics.snapshot":
		return s.observeSnapshot(record)

	case "runtime.stopped":
		return s.observeStopped(record)
	}

	return nil
}

func (s *runtimeLifecycleState) observeTransportEnd(
	record hostRecord,
	shutdownRequested bool,
) error {
	if s.phase != runtimeTransportEstablished {
		return errInvalidHostLifecycle
	}

	outcome, _ := record.record.String("outcome")
	reason, _ := record.record.String("reason")

	if !validTransportEnd(outcome, reason, shutdownRequested) {
		return errInvalidHostLifecycle
	}

	if s.id == 1 {
		if shutdownRequested || outcome != "interrupted" {
			return errInvalidHostLifecycle
		}
	} else if !shutdownRequested {
		return errInvalidHostLifecycle
	}

	s.phase = runtimeTransportEnded

	return nil
}

func validTransportEnd(
	outcome string,
	reason string,
	shutdownRequested bool,
) bool {
	switch reason {
	case "completed":
		return outcome == "completed"

	case "peer_eof":
		return outcome == "interrupted"

	case "shutdown_closed", "shutdown_cancelled":
		return shutdownRequested && outcome == "interrupted"

	default:
		return false
	}
}

func (s *runtimeLifecycleState) observeSnapshot(record hostRecord) error {
	trigger, _ := record.record.String("trigger")

	if s.phase >= runtimeFinalSnapshot {
		return errInvalidHostLifecycle
	}

	if trigger != "shutdown" {
		return nil
	}

	if s.phase != runtimeStopping ||
		s.shutdownEvents != runtimeShutdownEventCount ||
		s.servicesStopped != allRuntimeServices {
		return errInvalidHostLifecycle
	}

	s.phase = runtimeFinalSnapshot

	return nil
}

func (s *runtimeLifecycleState) observeStopped(record hostRecord) error {
	active, activeOK := record.record.Uint64("active_handlers")
	_, durationOK := record.record.Uint64("duration_ns")

	if s.phase != runtimeFinalSnapshot ||
		!activeOK ||
		active != 0 ||
		!durationOK {
		return errInvalidHostLifecycle
	}

	s.phase = runtimeStopped

	return nil
}
