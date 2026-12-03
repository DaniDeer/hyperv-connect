package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

func main() {
	vmID := flag.String("vm-id", "", "Authorized Hyper-V VM ID")
	flag.Parse()

	vm, err := guid.FromString(*vmID)
	if err != nil {
		log.Fatal("Invalid VM ID: ", err)
	}

	service, err := guid.FromString(
		"00000400-FACB-11E6-BD58-64006A7986D3",
	)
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

	log.Println("Waiting for authorized VM...")

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}

		remote, ok := conn.RemoteAddr().(*winio.HvsockAddr)
		if !ok || remote.VMID != vm {
			conn.Close()
			log.Println("Rejected unauthorized connection")
			continue
		}

		defer conn.Close()

		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			log.Fatal(err)
		}

		request := make([]byte, len("HELLO"))
		if _, err := io.ReadFull(conn, request); err != nil {
			log.Fatal(err)
		}

		if string(request) != "HELLO" {
			log.Fatal("Unexpected test message")
		}

		if _, err := io.WriteString(conn, "ACK"); err != nil {
			log.Fatal(err)
		}

		fmt.Println("PASS: authorized guest communication")
		return
	}
}
