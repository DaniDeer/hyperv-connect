package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/dependencylog"
	"github.com/DaniDeer/hyperv-connect/internal/gateway"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

const serviceID = "00000400-FACB-11E6-BD58-64006A7986D3"

const (
	hostShutdownRequestTimeout = time.Second
	hostShutdownDeadline       = 30 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	runHostProcess(
		ctx,
		hostShutdownDeadline,
		run,
		os.Stderr,
		os.Exit,
	)
}

func run(ctx context.Context) error {
	arguments, err := parseHostArguments(
		os.Args[1:],
		os.Stdout,
	)

	if errors.Is(err, flag.ErrHelp) {
		return nil
	}

	if err != nil {
		return err
	}

	mode := gateway.ForwardingAuditOnly
	enabledModes := 0

	if arguments.enableLocalTest {
		mode = gateway.ForwardingLocalEcho
		enabledModes++
	}

	if arguments.enableLocalRelay {
		mode = gateway.ForwardingLocalRelay
		enabledModes++
	}

	if arguments.enableExternalTest {
		mode = gateway.ForwardingExternalTest
		enabledModes++
	}

	if enabledModes > 1 {
		return fmt.Errorf(
			"forwarding test modes are mutually exclusive",
		)
	}

	if mode == gateway.ForwardingExternalTest &&
		arguments.configPath == "" &&
		arguments.allowedDestination == "" {
		return fmt.Errorf(
			"external TCP test requires an explicit destination",
		)
	}

	configuration, err := loadHostConfiguration(
		arguments.configPath,
		arguments.vmID,
		arguments.allowedDestination,
	)
	if err != nil {
		return fmt.Errorf(
			"%w: %w",
			errHostConfiguration,
			err,
		)
	}

	if configuration.declarative &&
		(mode == gateway.ForwardingLocalEcho ||
			mode == gateway.ForwardingLocalRelay) {
		return fmt.Errorf(
			"local forwarding test modes require legacy CLI configuration",
		)
	}

	if ctx.Err() != nil {
		return nil
	}

	logging, err := observability.NewManagedHostLogger(
		configuration.Telemetry().Logging(),
	)
	if err != nil {
		return fmt.Errorf(
			"%w: %w",
			errHostLoggingAcquisition,
			err,
		)
	}

	stopProcessDiagnostics := dependencylog.InstallProcessDiagnostics(
		logging.Logger,
	)

	runErr := serveHost(
		ctx,
		configuration,
		mode,
		logging.Logger,
	)

	// External diagnostic delivery must stop before releasing
	// the borrowed logging sink. Incomplete runtime shutdown
	// remains a fatal process-owned failure path.
	if !errors.Is(runErr, errHostRuntimeShutdown) {
		stopProcessDiagnostics()
	}

	return finishHostLogging(logging, runErr, os.Stderr)
}

// serveHost owns the host networking resources and borrows
// the process-owned logger.
//
// All normal returns occur after deferred host cleanup.
// Incomplete runtime shutdown is reported explicitly.
func serveHost(
	ctx context.Context,
	configuration hostConfiguration,
	mode gateway.ForwardingMode,
	logger *slog.Logger,
) (runErr error) {
	vmReference, err := observability.NewVMReferenceGenerator()
	if err != nil {
		return err
	}

	var t transport.Transport

	externalForwardingEnabled := mode == gateway.ForwardingExternalTest

	if externalForwardingEnabled {
		t, err = transport.NewExternalTransport()
		if err != nil {
			return fmt.Errorf(
				"external transport initialization: %w",
				err,
			)
		}
	}

	service, err := guid.FromString(serviceID)
	if err != nil {
		return fmt.Errorf("invalid service ID: %w", err)
	}

	if ctx.Err() != nil {
		return nil
	}

	listener, err := winio.ListenHvsock(&winio.HvsockAddr{
		VMID:      winio.HvsockGUIDWildcard(),
		ServiceID: service,
	})
	if err != nil {
		return fmt.Errorf("create Hyper-V listener: %w", err)
	}

	defer func() {
		_ = listener.Close()
	}()

	configMode := "legacy"

	if configuration.declarative {
		configMode = "declarative"
	}

	logger.Info(
		"host.started",
		slog.String("configuration.mode", configMode),
		slog.Int("authorized_vms", configuration.Count()),
		slog.String("forwarding.mode", mode.String()),
		slog.Bool("external_tcp.enabled", externalForwardingEnabled),
		slog.Bool("external_udp.enabled", externalForwardingEnabled),
	)

	runtimeContext, releaseShutdownContext := newHostShutdownContext(
		ctx,
		logger,
		func() {
			_ = listener.Close()
		},
		hostShutdownRequestTimeout,
	)
	defer func() {
		releaseShutdownContext()

		if errors.Is(
			context.Cause(runtimeContext),
			errHostShutdownRequestTimeout,
		) {
			runErr = errors.Join(
				runErr,
				errHostShutdownRequestTimeout,
			)
		}
	}()

	var runtimeID uint64

	for {
		if ctx.Err() != nil {
			return nil
		}

		logger.Info("host.waiting")

		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}

			return fmt.Errorf("accept VM transport: %w", err)
		}

		if ctx.Err() != nil {
			_ = conn.Close()
			return nil
		}

		remote, ok := conn.RemoteAddr().(*winio.HvsockAddr)
		if !ok {
			_ = conn.Close()

			logger.Warn(
				"vm.rejected",
				slog.String("reason", "invalid_transport_address"),
			)

			continue
		}

		accessPolicy, authorized := configuration.PolicyForVM(
			remote.VMID,
		)

		if !authorized {
			_ = conn.Close()

			logger.Warn(
				"vm.rejected",
				slog.String("reason", "unauthorized"),
			)

			continue
		}

		runtimeID++

		runtimeLogger := observability.NewRuntimeLogger(
			logger,
			vmReference(remote.VMID.String()),
			runtimeID,
		)

		runtimeLogger.Info("vm.connected")

		runtime, err := gateway.NewRuntime(
			runtimeContext,
			accessPolicy,
			mode,
			t,
			configuration.Telemetry(),
			runtimeLogger,
			configuration.Resources(),
		)
		if err != nil {
			runtimeLogger.Error(
				"runtime.initialization.failed",
			)

			if shutdownErr := runtime.Shutdown(conn); shutdownErr != nil { //nolint:contextcheck // Partial runtime cleanup requires an independent shutdown budget.
				return classifyRuntimeShutdownError(shutdownErr)
			}

			continue
		}

		runtimeLogger.Info("runtime.started")

		serveErr := runtime.Serve(conn) //nolint:contextcheck // Serve uses the context owned by the VM runtime.

		logRuntimeTransportEnd(
			runtimeLogger,
			gateway.TransportEndReason(serveErr, runtimeContext.Err() != nil),
		)

		if err := runtime.Shutdown(conn); err != nil { //nolint:contextcheck // Shutdown must remain possible after host cancellation.
			return classifyRuntimeShutdownError(err)
		}

		runtimeLogger.Info("runtime.cleanup.completed")
	}
}
