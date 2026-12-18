package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"

	"github.com/DaniDeer/hyperv-connect/internal/dependencylog"
	"github.com/DaniDeer/hyperv-connect/internal/gateway"
	"github.com/DaniDeer/hyperv-connect/internal/observability"

	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

const serviceID = "00000400-FACB-11E6-BD58-64006A7986D3"

func main() {
	if err := runWithSignals(); err != nil {
		_, _ = fmt.Fprintln(
			os.Stderr,
			"hyperv-connect:",
			hostFailureReason(err),
		)

		if errors.Is(err, errHostLoggingCleanup) &&
			hostFailureReason(err) != "logging_cleanup_failed" {
			_, _ = fmt.Fprintln(
				os.Stderr,
				"hyperv-connect: logging_cleanup_failed",
			)
		}

		if errors.Is(err, errHostLoggingReport) &&
			hostFailureReason(err) != "logging_diagnostic_report_failed" {
			_, _ = fmt.Fprintln(
				os.Stderr,
				"hyperv-connect: logging_diagnostic_report_failed",
			)
		}

		os.Exit(1)
	}
}

// runWithSignals owns the process signal context and releases
// it before main handles the final process outcome.
func runWithSignals() error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	return run(ctx)
}

func run(ctx context.Context) error {
	configPath := flag.String(
		"config",
		"",
		"Path to declarative YAML configuration",
	)

	vmID := flag.String(
		"vm-id",
		"",
		"Authorized Hyper-V VM ID",
	)

	allowedDestination := flag.String(
		"allow-tcp",
		"",
		"Allowed TCP destination (IPv4:port)",
	)

	enableLocalTest := flag.Bool(
		"enable-local-test-forwarding",
		false,
		"Enable isolated TCP echo test; no external forwarding",
	)

	enableLocalRelay := flag.Bool(
		"enable-local-relay-test",
		false,
		"Enable isolated TCP streaming relay test",
	)

	enableExternalTest := flag.Bool(
		"enable-external-tcp-test",
		false,
		"Enable authorized external TCP connectivity test",
	)

	flag.Parse()

	mode := gateway.ForwardingAuditOnly
	enabledModes := 0

	if *enableLocalTest {
		mode = gateway.ForwardingLocalEcho
		enabledModes++
	}

	if *enableLocalRelay {
		mode = gateway.ForwardingLocalRelay
		enabledModes++
	}

	if *enableExternalTest {
		mode = gateway.ForwardingExternalTest
		enabledModes++
	}

	if enabledModes > 1 {
		return fmt.Errorf(
			"forwarding test modes are mutually exclusive",
		)
	}

	if mode == gateway.ForwardingExternalTest &&
		*configPath == "" &&
		*allowedDestination == "" {
		return fmt.Errorf(
			"external TCP test requires an explicit destination",
		)
	}

	configuration, err := loadHostConfiguration(
		*configPath,
		*vmID,
		*allowedDestination,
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
) error {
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

	listenerCleanupDone := make(chan struct{})

	stopListenerCleanup := context.AfterFunc(ctx, func() {
		defer close(listenerCleanupDone)

		logger.Info("host.shutdown.requested")

		_ = listener.Close()
	})

	defer func() {
		if !stopListenerCleanup() {
			<-listenerCleanupDone
		}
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
			ctx,
			accessPolicy,
			mode,
			t,
			configuration.Telemetry(),
			runtimeLogger,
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

		if err := runtime.Serve(conn); err != nil { //nolint:contextcheck // Serve uses the context owned by the VM runtime.
			runtimeLogger.Info(
				"runtime.transport.ended",
				slog.String("outcome", "interrupted"),
			)
		} else {
			runtimeLogger.Info(
				"runtime.transport.ended",
				slog.String("outcome", "completed"),
			)
		}

		if err := runtime.Shutdown(conn); err != nil { //nolint:contextcheck // Shutdown must remain possible after host cancellation.
			return classifyRuntimeShutdownError(err)
		}

		runtimeLogger.Info("runtime.cleanup.completed")
	}
}
