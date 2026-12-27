package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestHeldTCPProbeTerminalErrorBoundaries(t *testing.T) {
	deep := error(io.EOF)

	for range heldTCPMaxErrorDepth {
		deep = fmt.Errorf("wrapped: %w", deep)
	}

	cases := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "nil",
		},
		{
			name: "plain EOF",
			err:  io.EOF,
			want: io.EOF,
		},
		{
			name: "single aggregate",
			err:  errors.Join(io.EOF),
			want: io.EOF,
		},
		{
			name: "wrapped single aggregate",
			err: fmt.Errorf(
				"read: %w",
				errors.Join(syscall.ECONNRESET),
			),
			want: syscall.ECONNRESET,
		},
		{
			name: "mixed aggregate",
			err: errors.Join(
				io.EOF,
				errHeldTCPTestFailure,
			),
		},
		{
			name: "wrapped mixed aggregate",
			err: fmt.Errorf(
				"read: %w",
				errors.Join(
					syscall.ECONNRESET,
					errHeldTCPTestFailure,
				),
			),
		},
		{
			name: "multiple identical causes",
			err:  errors.Join(io.EOF, io.EOF),
		},
		{
			name: "excessive error depth",
			err:  deep,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := heldTCPReadTerminal(tc.err)

			if !errors.Is(got, tc.want) {
				t.Fatalf("terminal=%v want=%v",
					got, tc.want)
			}
		})
	}
}

func TestHeldTCPProbeInvalidReadCount(t *testing.T) {
	for _, count := range []int{
		-1,
		heldTCPReadLimit + 1,
	} {
		conn := &heldTCPTestConn{
			readCount: count,
			readErr:   io.EOF,
		}

		closed, err := pollHeldTCP(
			t.Context(),
			conn,
			heldTCPTestWindow,
		)

		if closed ||
			!errors.Is(err, errHeldTCPObservationFailed) ||
			!errors.Is(err, io.EOF) {
			t.Fatalf("invalid count %d: closed=%v err=%v",
				count, closed, err)
		}
	}
}

func TestHeldTCPProbeObservedNoProgress(t *testing.T) {
	conn := &heldTCPTestConn{}

	closed, err := pollHeldTCP(
		t.Context(),
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, errHeldTCPObservationFailed) ||
		conn.reads != 1 {
		t.Fatalf("no progress: closed=%v reads=%d err=%v",
			closed, conn.reads, err)
	}
}

func TestHeldTCPProbeNativeEOF(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	if err := server.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	closed, err := pollHeldTCP(
		t.Context(),
		client,
		heldTCPPollWindow,
	)

	if err != nil || !closed {
		t.Fatalf("native TCP EOF: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeNativeDataAndEOF(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	payload := []byte("held TCP data")

	n, err := server.Write(payload)

	if err != nil || n != len(payload) {
		t.Fatalf("write: n=%d err=%v", n, err)
	}

	closed, err := pollHeldTCP(
		t.Context(),
		client,
		heldTCPPollWindow,
	)

	if err != nil || closed {
		t.Fatalf("native TCP data: closed=%v err=%v",
			closed, err)
	}

	if err := server.CloseWrite(); err != nil {
		t.Fatal(err)
	}

	closed, err = pollHeldTCP(
		t.Context(),
		client,
		heldTCPPollWindow,
	)

	if err != nil || !closed {
		t.Fatalf("native TCP termination: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeNativeQuietAndReuse(t *testing.T) {
	client, server := newTCPObservationTestPair(t)

	closed, err := pollHeldTCP(
		t.Context(),
		client,
		heldTCPTestWindow,
	)

	if err != nil || closed {
		t.Fatalf("native quiet window: closed=%v err=%v",
			closed, err)
	}

	payload := []byte("connection remains usable")

	n, err := server.Write(payload)

	if err != nil || n != len(payload) {
		t.Fatalf("write after observation: n=%d err=%v",
			n, err)
	}

	closed, err = pollHeldTCP(
		t.Context(),
		client,
		heldTCPPollWindow,
	)

	if err != nil || closed {
		t.Fatalf("reuse after quiet window: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeNativeBlockedCancellation(t *testing.T) {
	client, server := net.Pipe()

	closeProbeTestResource(t, client)
	closeProbeTestResource(t, server)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	timer := time.AfterFunc(
		heldTCPTestWindow,
		cancel,
	)
	defer timer.Stop()

	closed, err := pollHeldTCP(
		ctx,
		client,
		heldTCPPollWindow,
	)

	if closed || !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked cancellation: closed=%v err=%v",
			closed, err)
	}
}

func TestHeldTCPProbeExpiredParentDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	conn := &heldTCPTestConn{}

	closed, err := pollHeldTCP(
		ctx,
		conn,
		heldTCPTestWindow,
	)

	if closed ||
		!errors.Is(err, context.DeadlineExceeded) ||
		conn.reads != 0 ||
		conn.deadlineCalls != 0 {
		t.Fatalf("expired parent: closed=%v reads=%d err=%v",
			closed, conn.reads, err)
	}
}
