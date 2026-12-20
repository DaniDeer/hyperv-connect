package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/audit"
	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
)

// newForwarderAuditLogger gives each protocol an independent
// audit budget while sharing the runtime logging sink.
func newForwarderAuditLogger(
	telemetry *observability.Observability,
	protocol observability.Protocol,
) (*audit.Logger, error) {
	return audit.NewStructured(
		5,
		10,
		telemetry.Logger().With(
			"component", "forwarder",
			"protocol", protocol.String(),
		),
	)
}

// initializeObservability constructs the shared flow observer
// and protocol-specific audit loggers before handler registration.
func (r *Runtime) initializeObservability() error {
	telemetry := r.telemetry.Telemetry()

	observer, err := observability.NewFlowObserver(telemetry)
	if err != nil {
		return fmt.Errorf("create runtime flow observer: %w", err)
	}

	tcpAudit, err := newForwarderAuditLogger(
		telemetry,
		observability.ProtocolTCP,
	)
	if err != nil {
		return fmt.Errorf("create TCP audit logger: %w", err)
	}

	udpAudit, err := newForwarderAuditLogger(
		telemetry,
		observability.ProtocolUDP,
	)
	if err != nil {
		return fmt.Errorf("create UDP audit logger: %w", err)
	}

	r.flowObserver = observer
	r.tcpAudit = tcpAudit
	r.udpAudit = udpAudit

	tcpRegistration, err := observability.RegisterAuditMetrics(
		telemetry,
		observability.ProtocolTCP,
		tcpAudit.SuppressedTotal,
	)
	if err != nil {
		return fmt.Errorf("register TCP audit metrics: %w", err)
	}

	r.auditRegistrations = append(
		r.auditRegistrations,
		tcpRegistration,
	)

	udpRegistration, err := observability.RegisterAuditMetrics(
		telemetry,
		observability.ProtocolUDP,
		udpAudit.SuppressedTotal,
	)
	if err != nil {
		return fmt.Errorf("register UDP audit metrics: %w", err)
	}

	r.auditRegistrations = append(
		r.auditRegistrations,
		udpRegistration,
	)

	return nil
}

// startPeriodicCollection starts the optional diagnostic worker
// after successful runtime initialization.
//
// The runtime lifecycle owns cancellation and worker draining.
// This method is called once by the runtime constructor.
func (r *Runtime) startPeriodicCollection() {
	if r.telemetrySettings.Output() != config.MetricOutputLocal {
		return
	}

	interval := r.telemetrySettings.Interval()
	if interval <= 0 {
		return
	}

	telemetry := r.telemetry
	ctx := r.lifecycle.Context()

	if ctx.Err() != nil {
		return
	}

	r.startWorker(func() {
		if err := telemetry.RunPeriodicSnapshots(ctx, interval); err != nil {
			telemetry.Telemetry().Logger().Warn(
				"metrics.worker.failed",
				"component", "observability",
			)
		}
	})
}

// telemetryShutdownTimeout bounds each context-aware telemetry phase
// independently of the network shutdown budget and of each other.
const telemetryShutdownTimeout = 2 * time.Second

// shutdownObservability releases runtime-owned telemetry resources.
//
// The caller must ensure that network shutdown has completed and that
// no network handlers or service workers still use these resources.
//
// Final collection failures are reported independently of resource
// cleanup and do not prevent runtime replacement after successful cleanup.
//
// This method is intended for serialized runtime lifecycle operations.
func (r *Runtime) shutdownObservability() error {
	if r.telemetry == nil {
		return nil
	}

	collectionCtx, cancelCollection := context.WithTimeout(
		context.Background(),
		telemetryShutdownTimeout,
	)
	defer cancelCollection()

	var cleanupErr error

	// Collect while audit callbacks are still registered
	// and after all runtime workers have terminated.
	//
	// Local diagnostic output replaces the internal collection
	// when explicitly enabled. Never collect twice.
	var collectionErr error

	if r.telemetrySettings.Output() == config.MetricOutputLocal &&
		r.telemetrySettings.OnShutdown() {
		collectionErr = r.telemetry.EmitSnapshot(
			collectionCtx,
			observability.SnapshotShutdown,
		)
	} else {
		_, collectionErr = r.telemetry.Collect(collectionCtx)
	}

	cancelCollection()

	if collectionErr != nil {
		// Collection failure does not establish a resource leak.
		// Preserve failure evidence without exposing SDK error details.
		r.telemetry.Telemetry().Logger().Error(
			"metrics.collection.failed",
			"component", "observability",
			"trigger", "shutdown",
		)
	}

	// Attempt every callback deregistration, even if collection
	// or an earlier deregistration failed.
	for i := len(r.auditRegistrations) - 1; i >= 0; i-- {
		if err := r.auditRegistrations[i].Unregister(); err != nil {
			cleanupErr = errors.Join(
				cleanupErr,
				fmt.Errorf("unregister audit metrics: %w", err),
			)
		}
	}

	r.auditRegistrations = nil

	shutdownCtx, cancelShutdown := context.WithTimeout(
		context.Background(),
		telemetryShutdownTimeout,
	)
	defer cancelShutdown()

	if err := r.telemetry.Shutdown(shutdownCtx); err != nil {
		cleanupErr = errors.Join(
			cleanupErr,
			fmt.Errorf("shutdown telemetry provider: %w", err),
		)
	}

	// Release runtime ownership after the shutdown attempt.
	r.telemetry = nil
	r.flowObserver = nil
	r.tcpAudit = nil
	r.udpAudit = nil

	return cleanupErr
}
