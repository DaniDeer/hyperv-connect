package gateway

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/testutil"
)

type scriptedTCPListener struct {
	net.Listener
	accept func() (net.Conn, error)
	close  func() error
}

func (l *scriptedTCPListener) Accept() (net.Conn, error) {
	return l.accept()
}

func (l *scriptedTCPListener) Close() error {
	return l.close()
}

type limitedAcceptResult struct {
	conn net.Conn
	err  error
}

func awaitLimitedAccept(
	t *testing.T,
	result <-chan limitedAcceptResult,
) limitedAcceptResult {
	t.Helper()

	select {
	case accepted := <-result:
		return accepted

	case <-time.After(5 * time.Second):
		t.Fatal("listener accept did not terminate")
		return limitedAcceptResult{}
	}
}

func TestLimitedTCPListenerCapacity(t *testing.T) {
	first, firstPeer := net.Pipe()
	defer testutil.CloseResource(t, firstPeer)
	defer testutil.CloseResource(t, first)

	second, secondPeer := net.Pipe()
	defer testutil.CloseResource(t, secondPeer)
	defer testutil.CloseResource(t, second)

	var attempts atomic.Int32

	raw := &scriptedTCPListener{
		accept: func() (net.Conn, error) {
			switch attempts.Add(1) {
			case 1:
				return first, nil
			case 2:
				return second, nil
			default:
				return nil, errors.New("unexpected accept")
			}
		},
		close: func() error {
			return nil
		},
	}

	listener := newLimitedTCPListener(raw, 1)
	defer testutil.CloseResource(t, listener)

	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	result := make(chan limitedAcceptResult, 1)

	go func() {
		conn, err := listener.Accept()
		result <- limitedAcceptResult{conn, err}
	}()

	select {
	case accepted := <-result:
		if accepted.conn != nil {
			_ = accepted.conn.Close()
		}
		t.Fatal("accepted connection beyond configured capacity")

	case <-time.After(50 * time.Millisecond):
	}

	if attempts.Load() != 1 {
		t.Fatal("underlying accept exceeded capacity")
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	accepted := awaitLimitedAccept(t, result)
	if accepted.err != nil {
		t.Fatal(accepted.err)
	}

	defer testutil.CloseResource(t, accepted.conn)

	if attempts.Load() != 2 || len(listener.slots) != 1 {
		t.Fatal("released capacity was not reused")
	}

	t.Log("PASS: Capacity enforced before underlying accept")
	t.Log("PASS: Released connection capacity reused")
}

func TestLimitedTCPListenerCloseWhileSaturated(t *testing.T) {
	server, client := net.Pipe()
	defer testutil.CloseResource(t, server)
	defer testutil.CloseResource(t, client)

	var attempts atomic.Int32
	var closes atomic.Int32

	raw := &scriptedTCPListener{
		accept: func() (net.Conn, error) {
			if attempts.Add(1) != 1 {
				return nil, errors.New("unexpected accept")
			}

			return server, nil
		},
		close: func() error {
			closes.Add(1)
			return nil
		},
	}

	listener := newLimitedTCPListener(raw, 1)
	defer testutil.CloseResource(t, listener)

	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.CloseResource(t, conn)

	result := make(chan limitedAcceptResult, 1)

	go func() {
		conn, err := listener.Accept()
		result <- limitedAcceptResult{conn, err}
	}()

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	accepted := awaitLimitedAccept(t, result)

	if !errors.Is(accepted.err, net.ErrClosed) ||
		accepted.conn != nil {
		t.Fatalf("unexpected closed listener result: %+v", accepted)
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	if closes.Load() != 1 {
		t.Fatal("underlying listener closed multiple times")
	}

	if attempts.Load() != 1 {
		t.Fatal("unexpected underlying accept after closure")
	}

	// Listener closure must not release service-owned connections.
	if len(listener.slots) != 1 {
		t.Fatal("listener closure prematurely released active connection")
	}

	var workers sync.WaitGroup

	for range 8 {
		workers.Go(func() {
			if err := conn.Close(); err != nil {
				t.Errorf("connection close: %v", err)
			}
		})
	}

	workers.Wait()

	if len(listener.slots) != 0 {
		t.Fatal("connection capacity not released")
	}

	t.Log("PASS: Saturated accept interrupted by listener closure")
	t.Log("PASS: Concurrent connection close releases exactly one slot")
}

func TestLimitedTCPListenerAcceptFailure(t *testing.T) {
	expected := errors.New("injected accept failure")
	server, client := net.Pipe()
	defer testutil.CloseResource(t, server)
	defer testutil.CloseResource(t, client)

	var attempts atomic.Int32

	raw := &scriptedTCPListener{
		accept: func() (net.Conn, error) {
			if attempts.Add(1) == 1 {
				return nil, expected
			}

			return server, nil
		},
		close: func() error {
			return nil
		},
	}

	listener := newLimitedTCPListener(raw, 1)
	defer testutil.CloseResource(t, listener)

	conn, err := listener.Accept()

	if !errors.Is(err, expected) || conn != nil {
		t.Fatal("underlying accept failure not preserved")
	}

	if len(listener.slots) != 0 {
		t.Fatal("failed accept retained its admission slot")
	}

	result := make(chan limitedAcceptResult, 1)

	go func() {
		conn, err := listener.Accept()
		result <- limitedAcceptResult{conn, err}
	}()

	accepted := awaitLimitedAccept(t, result)
	if accepted.err != nil {
		t.Fatal(accepted.err)
	}

	defer testutil.CloseResource(t, accepted.conn)

	t.Log("PASS: Failed underlying accept does not consume capacity")
}

func TestLimitedTCPListenerCloseWhileAccepting(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	entered := make(chan struct{})
	done := make(chan struct{})

	raw := &scriptedTCPListener{
		accept: func() (net.Conn, error) {
			close(entered)
			<-done
			return nil, net.ErrClosed
		},
		close: func() error {
			close(done)
			return nil
		},
	}

	listener := newLimitedTCPListener(raw, 1)
	defer testutil.CloseResource(t, listener)

	result := make(chan limitedAcceptResult, 1)

	go func() {
		conn, err := listener.Accept()
		result <- limitedAcceptResult{conn, err}
	}()

	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("underlying accept not entered")
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	accepted := awaitLimitedAccept(t, result)

	if !errors.Is(accepted.err, net.ErrClosed) ||
		accepted.conn != nil {
		t.Fatal("unexpected accept result after shutdown")
	}

	if len(listener.slots) != 0 {
		t.Fatal("shutdown retained pending accept slot")
	}

	t.Log("PASS: Listener closure interrupts underlying accept")
}
