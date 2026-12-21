package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"

	"github.com/miekg/dns"
)

func TestDNSUDPDatagramAdmission(t *testing.T) {
	request := new(dns.Msg).SetQuestion(dnsName, dns.TypeA)

	valid, err := request.Pack()
	if err != nil {
		t.Fatal(err)
	}

	responsePacket := append([]byte(nil), valid...)
	responsePacket[2] |= 0x80

	invalidQuestions := append([]byte(nil), valid...)
	binary.BigEndian.PutUint16(invalidQuestions[4:6], 2)

	invalidOpcode := append([]byte(nil), valid...)
	invalidOpcode[2] = 0x28

	tests := []struct {
		name     string
		packet   []byte
		ignored  bool
		resolved bool
		rcode    int
	}{
		{
			name:     "valid",
			packet:   valid,
			resolved: true,
			rcode:    dns.RcodeSuccess,
		},
		{
			name:    "empty",
			ignored: true,
		},
		{
			name:    "short-header",
			packet:  valid[:5],
			ignored: true,
		},
		{
			name:    "response-packet",
			packet:  responsePacket,
			ignored: true,
		},
		{
			name:   "invalid-question-count",
			packet: invalidQuestions,
			rcode:  dns.RcodeFormatError,
		},
		{
			name:   "unsupported-opcode",
			packet: invalidOpcode,
			rcode:  dns.RcodeNotImplemented,
		},
		{
			name:   "truncated-question",
			packet: valid[:dnsWireHeaderSize+1],
			rcode:  dns.RcodeFormatError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false

			response := resolveDNSUDPDatagram(
				tt.packet,
				func(req *dns.Msg) *dns.Msg {
					called = true
					return new(dns.Msg).SetReply(req)
				},
			)

			if called != tt.resolved {
				t.Fatal("incorrect resolver admission")
			}

			if tt.ignored {
				if response != nil {
					t.Fatal("ignored packet produced a response")
				}

				return
			}

			if response == nil ||
				!response.Response ||
				response.Id != request.Id ||
				response.Rcode != tt.rcode {
				t.Fatalf("unexpected DNS response: %v", response)
			}

			if !tt.resolved && len(response.Question) != 0 {
				t.Fatal("malformed request sections were reflected")
			}
		})
	}
}

func TestDNSUDPDatagramEDNSLimit(t *testing.T) {
	request := new(dns.Msg).SetQuestion(dnsName, dns.TypeA)
	request.SetEdns0(4096, false)

	packet, err := request.Pack()
	if err != nil {
		t.Fatal(err)
	}

	response := resolveDNSUDPDatagram(
		packet,
		func(req *dns.Msg) *dns.Msg {
			return new(dns.Msg).SetReply(req)
		},
	)

	if response == nil {
		t.Fatal("valid EDNS request was ignored")
	}

	opt := response.IsEdns0()

	if opt == nil || opt.UDPSize() != 1232 {
		t.Fatal("EDNS response capacity not limited")
	}
}

func TestDNSUDPServiceCapacityAndDrain(t *testing.T) {
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, server)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{}, 4)
	release := make(chan struct{})

	var attempts atomic.Int32

	service := newDNSUDPService(
		server,
		func(request *dns.Msg) *dns.Msg {
			attempts.Add(1)

			switch request.Question[0].Name {
			case "hold.example.test.":
				started <- struct{}{}

				select {
				case <-release:
				case <-ctx.Done():
				}

			case "shutdown.example.test.":
				started <- struct{}{}
				<-ctx.Done()
			}

			return new(dns.Msg).SetReply(request)
		},
		slog.New(slog.DiscardHandler),
		1,
	)

	done := make(chan error, 1)

	go func() {
		done <- service.serve(ctx, cancel)
	}()

	drained := false

	defer func() {
		cancel()
		_ = server.Close()

		if drained {
			return
		}

		select {
		case err := <-done:
			if !errors.Is(err, net.ErrClosed) {
				t.Errorf("DNS UDP cleanup: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("DNS UDP service cleanup timeout")
		}
	}()

	rawClient, err := (&net.Dialer{}).DialContext(
		ctx,
		"udp4",
		server.LocalAddr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, rawClient)

	client := &dns.Conn{Conn: rawClient}

	send := func(name string) *dns.Msg {
		t.Helper()

		request := new(dns.Msg).SetQuestion(name, dns.TypeA)

		if err := client.WriteMsg(request); err != nil {
			t.Fatal(err)
		}

		return request
	}

	awaitStarted := func() {
		t.Helper()

		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("DNS worker did not start")
		}
	}

	read := func(request *dns.Msg) {
		t.Helper()

		if err := client.SetReadDeadline(
			time.Now().Add(5 * time.Second),
		); err != nil {
			t.Fatal(err)
		}

		response, err := client.ReadMsg()
		if err != nil {
			t.Fatal(err)
		}

		if response.Id != request.Id {
			t.Fatal("unexpected response identity")
		}
	}

	first := send("hold.example.test.")
	awaitStarted()

	send("overflow.example.test.")

	if err := client.SetReadDeadline(
		time.Now().Add(200 * time.Millisecond),
	); err != nil {
		t.Fatal(err)
	}

	_, err = client.ReadMsg()

	var netErr net.Error

	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected excess request to be dropped: %v", err)
	}

	if attempts.Load() != 1 || len(service.slots) != 1 {
		t.Fatal("UDP worker capacity exceeded")
	}

	t.Log("PASS: Excess UDP request discarded before worker creation")

	close(release)
	read(first)

	waitCtx, waitCancel := context.WithTimeout(ctx, 5*time.Second)
	defer waitCancel()

	waitForCapacityCondition(
		t,
		waitCtx,
		"released DNS UDP slot",
		func() bool {
			return len(service.slots) == 0
		},
	)

	read(send("recovery.example.test."))

	waitForCapacityCondition(
		t,
		waitCtx,
		"released recovery slot",
		func() bool {
			return len(service.slots) == 0
		},
	)

	t.Log("PASS: UDP request capacity recovered")

	send("shutdown.example.test.")
	awaitStarted()

	// Closing the receive socket must cancel active resolution
	// and drain the worker before returning from serve.
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		drained = true

		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("unexpected receive termination: %v", err)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("DNS UDP worker drain timeout")
	}

	if len(service.slots) != 0 || ctx.Err() == nil {
		t.Fatal("DNS UDP resources remained after shutdown")
	}

	t.Log("PASS: Active DNS UDP requests cancelled and drained")
}
