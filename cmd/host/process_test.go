package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHostProcessExitCodes(t *testing.T) {
	for _, tt := range []struct {
		name       string
		err        error
		code       int
		diagnostic string
	}{
		{
			name: "success",
			code: 0,
		},
		{
			name:       "operation failure",
			err:        errHostRuntimeShutdown,
			code:       1,
			diagnostic: "runtime_shutdown_incomplete",
		},
		{
			name:       "command line failure",
			err:        errHostCommandLine,
			code:       2,
			diagnostic: "invalid_command_line",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer

			code := -1

			runHostProcess(
				t.Context(),
				5*time.Second,
				func(context.Context) error {
					return tt.err
				},
				&output,
				func(value int) {
					code = value
				},
			)

			if code != tt.code {
				t.Fatalf("exit code: got %d, want %d", code, tt.code)
			}

			if tt.diagnostic == "" {
				if output.Len() != 0 {
					t.Fatal("unexpected success diagnostic")
				}
			} else if !strings.Contains(
				output.String(),
				tt.diagnostic,
			) {
				t.Fatal("missing failure diagnostic")
			}
		})
	}
}

func TestHostProcessWatchdogBlockedReporting(t *testing.T) {
	ctx, requestShutdown := context.WithCancel(t.Context())
	defer requestShutdown()

	writer := &shutdownOrderWriter{
		entered: make(chan string, 1),
		release: make(chan struct{}),
	}

	releaseWriter := sync.OnceFunc(func() {
		close(writer.release)
	})
	defer releaseWriter()

	exits := make(chan int, 2)
	done := make(chan struct{})

	go func() {
		defer close(done)

		runHostProcess(
			ctx,
			100*time.Millisecond,
			func(context.Context) error {
				requestShutdown()
				return errHostRuntimeShutdown
			},
			writer,
			func(code int) {
				exits <- code
			},
		)
	}()

	select {
	case <-writer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("final failure reporting did not start")
	}

	select {
	case code := <-exits:
		if code != 1 {
			t.Fatalf("unexpected watchdog exit code: %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked reporting prevented watchdog termination")
	}

	releaseWriter()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("process test did not complete")
	}
}

func TestHostProcessWatchdogThroughExit(t *testing.T) {
	ctx, requestShutdown := context.WithCancel(t.Context())
	defer requestShutdown()

	entered := make(chan struct{})
	unblock := make(chan struct{})

	releaseExit := sync.OnceFunc(func() {
		close(unblock)
	})
	defer releaseExit()

	expired := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)

		runHostProcess(
			ctx,
			100*time.Millisecond,
			func(context.Context) error {
				return nil
			},
			io.Discard,
			func(code int) {
				if code == 0 {
					close(entered)
					<-unblock
					return
				}

				if code == 1 {
					close(expired)
				}
			},
		)
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("process exit did not start")
	}

	requestShutdown()

	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		t.Fatal("watchdog stopped before process exit")
	}

	releaseExit()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("process exit test did not complete")
	}
}
