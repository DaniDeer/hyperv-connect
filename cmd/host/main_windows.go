package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"

	"github.com/DaniDeer/hyperv-connect/internal/gateway"

	"github.com/DaniDeer/hyperv-connect/internal/transport"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

const serviceID = "00000400-FACB-11E6-BD58-64006A7986D3"

func main() {
	if err := runWithSignals(); err != nil {
		log.Fatal("Host process failed: ", err)
	}

	log.Println("Host process stopped")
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
			"host configuration: %w",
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

	var t transport.Transport
	var externalForwardingEnabled bool

	if mode == gateway.ForwardingExternalTest {
		t, err = transport.NewExternalTransport()
		if err != nil {
			return fmt.Errorf(
				"external transport initialization: %w", err,
			)
		}

		externalForwardingEnabled = true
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
	// Fallback cleanup; cancellation may already have closed the listener.
	defer func() {
		_ = listener.Close()
	}()

	// Closing the listener interrupts a pending Accept call.
	listenerCleanupDone := make(chan struct{})

	stopListenerCleanup := context.AfterFunc(ctx, func() {
		defer close(listenerCleanupDone)

		log.Println("Host process shutdown requested")

		_ = listener.Close()
	})

	defer func() {
		if !stopListenerCleanup() {
			<-listenerCleanupDone
		}
	}()

	log.Println("Controlled gVisor networking experiment")
	if configuration.declarative {
		log.Println("Configuration mode: declarative")
	} else {
		log.Println("Configuration mode: legacy CLI")
	}

	log.Printf(
		"Authorized virtual machines: %d",
		configuration.Count(),
	)
	log.Printf("Forwarding mode: %s", mode)
	if externalForwardingEnabled {
		log.Println("External TCP forwarding: configured")
	} else {
		log.Println("External TCP forwarding: disabled")
	}

	log.Println("External UDP forwarding: not integrated")
	log.Println("DNS resolution: per-VM network policy")
	log.Println("Runtime isolation: per authorized VM transport")
	log.Println("Controlled process shutdown: enabled")

	var runtimeID uint64

	for {
		if ctx.Err() != nil {
			return nil
		}

		log.Println("Waiting for authorized VM...")

		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}

			return fmt.Errorf("accept VM transport: %w", err)
		}

		// Reject connections accepted concurrently with
		// process cancellation.
		if ctx.Err() != nil {
			_ = conn.Close()
			return nil
		}

		remote, ok := conn.RemoteAddr().(*winio.HvsockAddr)
		if !ok {
			_ = conn.Close()
			log.Println("Rejected unknown transport address")
			continue
		}

		accessPolicy, authorized := configuration.PolicyForVM(
			remote.VMID,
		)

		if !authorized {
			_ = conn.Close()
			log.Printf(
				"Rejected unauthorized VM: vm=%s",
				remote.VMID,
			)
			continue
		}

		runtimeID++

		log.Printf(
			"Authorized VM connected: runtime=%d",
			runtimeID,
		)

		runtime, err := gateway.NewRuntime(
			ctx,
			accessPolicy,
			mode,
			t,
			configuration.Telemetry(),
		)
		if err != nil {
			log.Printf(
				"VM runtime initialization failed: runtime=%d error=%v",
				runtimeID,
				err,
			)

			if shutdownErr := runtime.Shutdown(conn); shutdownErr != nil { //nolint:contextcheck // Partial runtime cleanup requires an independent shutdown budget.
				return fmt.Errorf(
					"runtime initialization cleanup failed: runtime=%d: %w",
					runtimeID,
					shutdownErr,
				)
			}

			continue
		}

		log.Printf(
			"VM runtime started: runtime=%d",
			runtimeID,
		)

		if err := runtime.Serve(conn); err != nil { //nolint:contextcheck // Serve uses the context owned by the VM runtime.
			log.Printf(
				"VM transport ended: runtime=%d error=%v",
				runtimeID,
				err,
			)
		} else {
			log.Printf(
				"VM transport ended: runtime=%d",
				runtimeID,
			)
		}

		if err := runtime.Shutdown(conn); err != nil { //nolint:contextcheck // Shutdown must remain possible after host cancellation.
			return fmt.Errorf(
				"VM runtime shutdown failed: runtime=%d: %w",
				runtimeID,
				err,
			)
		}

		log.Printf(
			"VM runtime cleanup completed: runtime=%d",
			runtimeID,
		)
	}
}
