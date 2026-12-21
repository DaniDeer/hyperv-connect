package gateway

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"go.opentelemetry.io/otel/metric"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/DaniDeer/hyperv-connect/internal/audit"
	"github.com/DaniDeer/hyperv-connect/internal/config"
	"github.com/DaniDeer/hyperv-connect/internal/dnsproxy"
	"github.com/DaniDeer/hyperv-connect/internal/lifecycle"
	"github.com/DaniDeer/hyperv-connect/internal/observability"
	"github.com/DaniDeer/hyperv-connect/internal/policy"
	"github.com/DaniDeer/hyperv-connect/internal/transport"
)

const (
	gatewayIP       = "192.168.127.1"
	gatewayMAC      = "5a:94:ef:e4:0c:dd"
	subnet          = "192.168.127.0/24"
	dnsName         = "gateway.hyperv-connect.test."
	mtu             = 1500
	nicID           = 1
	shutdownTimeout = 15 * time.Second
)

type bufferedConn struct {
	net.Conn
	reader               *bufio.Reader
	shutdownCloseStarted atomic.Bool
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)

	if err != nil &&
		c.shutdownCloseStarted.Load() &&
		transport.IsHVSockReadAbort(err) {
		return n, &localTransportAbortError{err: err}
	}

	return n, err
}

// Runtime owns the networking resources associated
// with one authorized VM transport connection.
type Runtime struct {
	logger             *slog.Logger
	telemetrySettings  config.TelemetrySettings
	resourceSettings   config.ResourceSettings
	telemetry          *observability.Local
	flowObserver       *observability.FlowObserver
	tcpAudit           *audit.Logger
	udpAudit           *audit.Logger
	auditRegistrations []metric.Registration

	lifecycle     *lifecycle.Runtime
	stack         *stack.Stack
	networkSwitch *tap.Switch
	t             transport.Transport
	dnsResolver   dnsproxy.Resolver

	closers []func(context.Context)
	workers sync.WaitGroup
}

// NewRuntime creates a network runtime for one authorized VM connection.
//
// The runtime borrows the explicitly supplied logger.
// The caller owns logger resources and runtime shutdown,
// including partially initialized runtimes.
func NewRuntime(
	parent context.Context,
	p policy.Policy,
	mode ForwardingMode,
	t transport.Transport,
	telemetrySettings config.TelemetrySettings,
	logger *slog.Logger,
	resourceSettings config.ResourceSettings,
) (*Runtime, error) {
	runtime := &Runtime{
		logger:            logger,
		telemetrySettings: telemetrySettings,
		resourceSettings:  resourceSettings,
		lifecycle:         lifecycle.New(parent),
		t:                 t,
	}

	if mode == ForwardingExternalTest && t == nil {
		return runtime, fmt.Errorf(
			"external forwarding requires a transport provider",
		)
	}

	if logger == nil {
		return runtime, fmt.Errorf("runtime logger is required")
	}

	runtime.telemetry = observability.NewLocal(logger)

	if err := runtime.initializeObservability(); err != nil {
		return runtime, err
	}

	// The caller owns shutdown, including partially initialized
	// runtimes. Keep telemetry available until network cleanup.
	if err := runtime.createNetwork(p, mode); err != nil { //nolint:contextcheck // Network handlers use the runtime-owned context.
		return runtime, err
	}

	if err := runtime.startServices(); err != nil { //nolint:contextcheck // Internal services inherit the runtime lifecycle context.
		return runtime, err
	}

	// Detect service failures already observed during
	// initialization. Later failures cancel Serve.
	if cause := context.Cause(runtime.lifecycle.Context()); errors.Is( //nolint:contextcheck // Inspect the cancellation cause of the runtime-owned context.
		cause,
		ErrRuntimeServiceFailure,
	) {
		return runtime, cause
	}

	runtime.startPeriodicCollection() //nolint:contextcheck // The periodic worker inherits the runtime lifecycle context.

	return runtime, nil
}

// runtimeLogger returns the borrowed runtime logger.
//
// A discarded logger permits cleanup of partially initialized
// runtimes whose logging dependency was not established.
func (r *Runtime) runtimeLogger() *slog.Logger {
	if r.logger == nil {
		return slog.New(slog.DiscardHandler)
	}

	return r.logger
}

// Serve handles the transport associated with this runtime.
func (r *Runtime) Serve(conn net.Conn) (serveErr error) {
	// Runtime-owned service failures must not be obscured
	// by secondary transport closure errors.
	defer func() {
		if cause := context.Cause(r.lifecycle.Context()); errors.Is(
			cause,
			ErrRuntimeServiceFailure,
		) {
			serveErr = cause
		}
	}()

	if cause := context.Cause(r.lifecycle.Context()); errors.Is(
		cause,
		ErrRuntimeServiceFailure,
	) {
		return cause
	}

	reader := bufio.NewReader(conn)

	transportConn := &bufferedConn{
		Conn:   conn,
		reader: reader,
	}

	transportCleanupDone := make(chan struct{})

	stop := context.AfterFunc(
		r.lifecycle.Context(),
		func() {
			defer close(transportCleanupDone)

			transportConn.shutdownCloseStarted.Store(true)
			_ = conn.Close()
		},
	)

	defer func() {
		if !stop() {
			<-transportCleanupDone
		}
	}()

	if err := conn.SetDeadline(
		time.Now().Add(10 * time.Second),
	); err != nil {
		return err
	}

	req, err := http.ReadRequest(reader)
	if err != nil {
		return err
	}

	if req.Method != http.MethodPost ||
		req.URL.Path != "/connect" ||
		req.ContentLength != 0 ||
		len(req.TransferEncoding) != 0 {
		return fmt.Errorf("invalid connection request")
	}

	// The validated handshake has no request body.
	if err := req.Body.Close(); err != nil {
		return fmt.Errorf("close connection request body: %w", err)
	}

	if err := conn.SetDeadline(time.Time{}); err != nil {
		return err
	}

	r.runtimeLogger().Info("runtime.transport.established")

	if err := r.networkSwitch.Accept(
		r.lifecycle.Context(),
		transportConn,
		types.HyperKitProtocol,
	); err != nil {
		return &transportServeError{err: err}
	}

	return nil
}

// ErrRuntimeServiceFailure indicates an unexpected termination
// of an internal gateway service while the runtime was active.
//
// The runtime must be shut down before accepting another
// transport connection. The error deliberately excludes
// underlying service and network details.
var ErrRuntimeServiceFailure = errors.New(
	"internal gateway service failed",
)

// ErrRuntimeTelemetryShutdown indicates that network shutdown
// completed but final runtime telemetry cleanup failed.
//
// Network handlers and service workers have stopped before
// this error can be returned. Logger ownership remains with
// the application composition root.
var ErrRuntimeTelemetryShutdown = errors.New(
	"runtime telemetry shutdown failed",
)

// Shutdown stops admission, cancels sessions and services,
// and destroys the network stack within a shared time budget.
//
// Telemetry cleanup follows successful network shutdown.
// A failed shutdown must be treated as fatal by the caller.
// The runtime must not be reused.
func (r *Runtime) Shutdown(conn net.Conn) error {
	return r.shutdown(conn, shutdownTimeout)
}

func (r *Runtime) shutdown(
	conn net.Conn,
	timeout time.Duration,
) error {
	started := time.Now()
	logger := r.runtimeLogger()

	logger.Info(
		"runtime.stopping",
		slog.Int("active_handlers", r.lifecycle.Active()),
	)

	r.lifecycle.Stop()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		timeout,
	)
	defer cancel()

	steps := []lifecycle.ShutdownStep{
		{
			Name: "close transport",
			Run: func(context.Context) error {
				// The transport may already have been closed
				// by the switch or cancellation callback.
				if conn != nil {
					_ = conn.Close()
				}

				return nil
			},
		},
		{
			Name: "stop internal services",
			Run: func(ctx context.Context) error {
				for i := len(r.closers) - 1; i >= 0; i-- {
					if err := ctx.Err(); err != nil {
						return err
					}

					r.closers[i](ctx)
				}

				return ctx.Err()
			},
		},
		{
			Name: "drain admitted handlers",
			Run: func(ctx context.Context) error {
				return r.lifecycle.Wait(ctx)
			},
		},
		{
			Name: "drain service workers",
			Run: func(context.Context) error {
				r.workers.Wait()
				return nil
			},
		},
		{
			Name: "destroy network stack",
			Run: func(context.Context) error {
				if r.stack != nil {
					r.stack.Destroy()
				}

				return nil
			},
		},
	}

	// Instrument each step independently while preserving
	// the shared shutdown deadline and execution order.
	for i := range steps {
		name := steps[i].Name
		run := steps[i].Run

		steps[i].Run = func(ctx context.Context) error {
			stepStarted := time.Now()

			logger.Info(
				"runtime.shutdown.step.started",
				slog.String("step", name),
			)

			if err := run(ctx); err != nil {
				logger.Error(
					"runtime.shutdown.step.failed",
					slog.String("step", name),
					slog.Int64(
						"duration_ns",
						time.Since(stepStarted).Nanoseconds(),
					),
					slog.String(
						"reason",
						shutdownFailureReason(err),
					),
				)

				return err
			}

			logger.Info(
				"runtime.shutdown.step.completed",
				slog.String("step", name),
				slog.Int64(
					"duration_ns",
					time.Since(stepStarted).Nanoseconds(),
				),
			)

			return nil
		}
	}

	if err := lifecycle.Shutdown(ctx, steps...); err != nil {
		logger.Error(
			"runtime.shutdown.failed",
			slog.String(
				"reason",
				shutdownFailureReason(err),
			),
		)

		return fmt.Errorf(
			"runtime shutdown failed after %s: %w",
			time.Since(started),
			err,
		)
	}

	// Network handlers and service workers have drained,
	// and the network stack has been destroyed.
	if err := r.shutdownObservability(); err != nil {
		logger.Error("runtime.telemetry.shutdown.failed")

		return fmt.Errorf(
			"%w: %w",
			ErrRuntimeTelemetryShutdown,
			err,
		)
	}

	logger.Info(
		"runtime.stopped",
		slog.Int64(
			"duration_ns",
			time.Since(started).Nanoseconds(),
		),
		slog.Int("active_handlers", r.lifecycle.Active()),
	)

	return nil
}

// shutdownFailureReason exposes bounded failure categories
// without serializing arbitrary underlying error messages.
func shutdownFailureReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"

	case errors.Is(err, context.Canceled):
		return "cancelled"

	default:
		return "shutdown_failed"
	}
}
