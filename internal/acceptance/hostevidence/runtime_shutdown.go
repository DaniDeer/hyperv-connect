package hostevidence

const (
	// Five shutdown steps, each with a start and completion event.
	runtimeShutdownEventCount = 10

	// The fourth completed step drains all service workers.
	runtimeServiceDrainEventCount = 8
)

func (s *runtimeLifecycleState) observeShutdownStep(record hostRecord) error {
	steps := [...]string{
		"close transport",
		"stop internal services",
		"drain admitted handlers",
		"drain service workers",
		"destroy network stack",
	}

	if s.phase != runtimeStopping ||
		s.shutdownEvents >= runtimeShutdownEventCount {
		return errInvalidHostLifecycle
	}

	step, _ := record.record.String("step")

	if step != steps[s.shutdownEvents/2] {
		return errInvalidHostLifecycle
	}

	expected := "runtime.shutdown.step.started"

	if s.shutdownEvents%2 == 1 {
		expected = "runtime.shutdown.step.completed"
	}

	if record.message != expected {
		return errInvalidHostLifecycle
	}

	if expected == "runtime.shutdown.step.completed" {
		if _, ok := record.record.Uint64("duration_ns"); !ok {
			return errInvalidHostLifecycle
		}

		if s.shutdownEvents+1 == runtimeServiceDrainEventCount &&
			s.servicesStopped != allRuntimeServices {
			return errInvalidHostLifecycle
		}
	}

	s.shutdownEvents++

	return nil
}
