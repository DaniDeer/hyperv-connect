package main

import (
	"context"
	"flag"
	"log"

	"controlled-connectivity/internal/policy"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

const serviceID = "00000400-FACB-11E6-BD58-64006A7986D3"

func main() {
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
		log.Fatal(
			"Local echo and relay test modes are mutually exclusive",
		)
	}

	accessPolicy, err := policy.New(*allowedDestination)
	if err != nil {
		log.Fatal("Invalid access policy: ", err)
	}

	vm, err := guid.FromString(*vmID)
	if err != nil {
		log.Fatal("Invalid VM ID: ", err)
	}

	service, err := guid.FromString(serviceID)
	if err != nil {
		log.Fatal(err)
	}

	listener, err := winio.ListenHvsock(&winio.HvsockAddr{
		VMID:      winio.HvsockGUIDWildcard(),
		ServiceID: service,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	log.Println("Isolated gVisor networking experiment")
	log.Println("External forwarding: disabled")
	log.Printf("Local TCP test: %t", *enableLocalTest)
	log.Printf("Local relay test: %t", *enableLocalRelay)
	log.Println("Runtime isolation: per authorized VM transport")

	var runtimeID uint64

	for {
		log.Println("Waiting for authorized VM...")

		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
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
			context.Background(),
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
				log.Fatal("Runtime cleanup failed: ", shutdownErr)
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
			log.Fatalf(
				"VM runtime shutdown failed: runtime=%d error=%v",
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
