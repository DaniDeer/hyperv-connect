package hostevidence

import (
	"errors"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const transportDiagnosticWindow = time.Second

const diagnosticRuntimeCount = 2

var (
	errUnexpectedHostFailure = errors.New(
		"host evidence: unexpected lifecycle failure",
	)
	errInvalidHostTransportEvidence = errors.New(
		"host evidence: invalid transport termination evidence",
	)
)

type transportEndEvidence struct {
	timestamp time.Time
	level     string
	outcome   string
	reason    string
}

type transportDiagnosticState struct {
	established       uint64
	shutdownRequested bool
}

type transportDiagnosticIndex struct {
	state transportDiagnosticState
	ends  [diagnosticRuntimeCount]transportEndEvidence
}

// evaluateHostDiagnostics rejects lifecycle failures and error-level
// records except narrowly correlated transport interruption diagnostics.
func evaluateHostDiagnostics(snapshot evidence.Snapshot) error {
	var index transportDiagnosticIndex

	// Collect the unique transport-end observation of each runtime.
	// This supports diagnostics emitted before or after their end event.
	if _, err := visitHostRecords(snapshot, index.collect); err != nil {
		return err
	}

	// Replay the original event positions to bind each diagnostic to
	// the latest established runtime and shutdown-request state.
	var state transportDiagnosticState

	_, err := visitHostRecords(
		snapshot,
		func(record hostRecord) error {
			state.observe(record)

			if record.level != "ERROR" {
				return nil
			}

			if !index.correlates(record, state) {
				return errUnexpectedHostFailure
			}

			return nil
		},
	)

	return err
}

func (s *transportDiagnosticState) observe(record hostRecord) {
	switch record.message {
	case "runtime.transport.established":
		s.established = record.runtimeID
	case "host.shutdown.requested":
		s.shutdownRequested = true
	}
}

func (i *transportDiagnosticIndex) collect(record hostRecord) error {
	if isHostFailureEvent(record.message) {
		return errUnexpectedHostFailure
	}

	if record.message == "runtime.transport.established" {
		if record.runtimeID != i.state.established+1 ||
			record.runtimeID > diagnosticRuntimeCount {
			return errInvalidHostTransportEvidence
		}
	}

	i.state.observe(record)

	if record.message != "runtime.transport.ended" {
		return nil
	}

	return i.collectEnd(record)
}

func (i *transportDiagnosticIndex) collectEnd(record hostRecord) error {
	runtimeID := record.runtimeID

	if runtimeID == 0 ||
		runtimeID > diagnosticRuntimeCount ||
		runtimeID != i.state.established {
		return errInvalidHostTransportEvidence
	}

	if !i.ends[runtimeID-1].timestamp.IsZero() {
		return errInvalidHostTransportEvidence
	}

	outcome, _ := record.record.String("outcome")
	reason, _ := record.record.String("reason")

	if !validTransportEnd(
		outcome,
		reason,
		i.state.shutdownRequested,
	) {
		return errInvalidHostTransportEvidence
	}

	i.ends[runtimeID-1] = transportEndEvidence{
		timestamp: record.timestamp,
		level:     record.level,
		outcome:   outcome,
		reason:    reason,
	}

	return nil
}

func (i *transportDiagnosticIndex) correlates(
	record hostRecord,
	state transportDiagnosticState,
) bool {
	category, valid := transportDiagnosticCategory(record)

	if !valid ||
		state.established == 0 ||
		state.established > diagnosticRuntimeCount {
		return false
	}

	end := i.ends[state.established-1]

	if end.timestamp.IsZero() ||
		end.level != "INFO" ||
		end.outcome != "interrupted" {
		return false
	}

	if !matchesTransportDiagnosticReason(
		category,
		end.reason,
		state.shutdownRequested,
	) {
		return false
	}

	elapsed := end.timestamp.Sub(record.timestamp)

	return elapsed >= -transportDiagnosticWindow &&
		elapsed <= transportDiagnosticWindow
}

func transportDiagnosticCategory(record hostRecord) (string, bool) {
	if record.message != "dependency.diagnostic" ||
		record.runtimeID != 0 ||
		record.vmID != "" {
		return "", false
	}

	dependency, _ := record.record.String("dependency")
	category, _ := record.record.String("diagnostic.category")
	suppressed, ok := record.record.Uint64("suppressed_total")

	if dependency != "gvisor-tap-vsock" ||
		!ok ||
		suppressed != 0 {
		return "", false
	}

	switch category {
	case "transport_eof", "transport_closed":
		return category, true
	default:
		return "", false
	}
}

func matchesTransportDiagnosticReason(
	category string,
	reason string,
	shutdownRequested bool,
) bool {
	switch category {
	case "transport_eof":
		return reason == "peer_eof"

	case "transport_closed":
		return shutdownRequested &&
			(reason == "shutdown_closed" ||
				reason == "shutdown_cancelled")

	default:
		return false
	}
}

func isHostFailureEvent(message string) bool {
	switch message {
	case "host.failed",
		"runtime.initialization.failed",
		"runtime.shutdown.failed",
		"runtime.shutdown.step.failed",
		"runtime.telemetry.shutdown.failed",
		"service.failed",
		"service.shutdown.failed",
		"metrics.worker.failed",
		"metrics.collection.failed",
		"logging.diagnostics":
		return true

	default:
		return false
	}
}
