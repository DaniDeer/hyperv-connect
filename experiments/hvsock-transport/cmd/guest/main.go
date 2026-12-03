package main

import (
	"fmt"
	"io"
	"log"
	"time"

	"github.com/mdlayher/vsock"
)

func main() {
	conn, err := vsock.Dial(2, 1024, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		log.Fatal(err)
	}

	if _, err := io.WriteString(conn, "HELLO"); err != nil {
		log.Fatal(err)
	}

	response := make([]byte, len("ACK"))
	if _, err := io.ReadFull(conn, response); err != nil {
		log.Fatal(err)
	}

	if string(response) != "ACK" {
		log.Fatal("Unexpected response")
	}

	fmt.Println("PASS: native Hyper-V socket communication")
}
