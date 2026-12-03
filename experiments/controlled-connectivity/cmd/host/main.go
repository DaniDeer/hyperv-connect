package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"

	"controlled-connectivity/internal/policy"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

const serviceID = "00000400-FACB-11E6-BD58-64006A7986D3"

func main() {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	if err := run(ctx); err != nil {
		log.Fatal("Host process failed: ", err)
	}

	log.Println("Host process stopped")
}

func run(ctx context.Context) error {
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

	flag.Parse()

	if *enableLocalTest && *enableLocalRelay {
		return fmt.Errorf(
			"local echo and relay test modes are mutually exclusive",
		)
	}

	accessPolicy, err := policy.New(*allowedDestination)
	if err != nil {
		return fmt.Errorf("invalid access policy: %w", err)
	}

	vm, err := guid.FromString(*vmID)
	if err != nil {
		return fmt.Errorf("invalid VM ID: %w", err)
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
	defer listener.Close()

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

	log.Println("Isolated gVisor networking experiment")
	log.Println("External forwarding: disabled")
	log.Printf("Local TCP test: %t", *enableLocalTest)
	log.Printf("Local relay test: %t", *enableLocalRelay)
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
		if !ok || remote.VMID != vm {
			_ = conn.Close()
			log.Println("Rejected unauthorized VM")
			continue
		}

		runtimeID++

		log.Printf(
			"Authorized VM connected: runtime=%d",
			runtimeID,
		)

		runtime, err := newNetworkRuntime(
			ctx,
			accessPolicy,
			*enableLocalTest,
			*enableLocalRelay,
		)
		if err != nil {
			log.Printf(
				"VM runtime initialization failed: runtime=%d error=%v",
				runtimeID,
				err,
			)

			if shutdownErr := runtime.Shutdown(conn); shutdownErr != nil {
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

		if err := runtime.Serve(conn); err != nil {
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

		if err := runtime.Shutdown(conn); err != nil {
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
