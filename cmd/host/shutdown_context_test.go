package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type shutdownOrderWriter struct {
	entered chan string
	release chan struct{}
}

func (w *shutdownOrderWriter) Write(p []byte) (int, error) {
	w.entered <- string(p)
	<-w.release

	return len(p), nil
}

func TestHostShutdownContextOrdering(t *testing.T) {
	parent, requestShutdown := context.WithCancel(t.Context())
	defer requestShutdown()

	writer := &shutdownOrderWriter{
		entered: make(chan string, 1),
		release: make(chan struct{}),
	}

	logger := slog.New(slog.NewJSONHandler(writer, nil))
	listenerClosed := make(chan struct{})

	runtimeContext, release := newHostShutdownContext(
		parent,
		logger,
		func() {
			close(listenerClosed)
		},
	)

	var releaseWriterOnce sync.Once

	releaseWriter := func() {
		releaseWriterOnce.Do(func() {
			close(writer.release)
		})
	}

	defer func() {
		releaseWriter()
		release()
	}()

	requestShutdown()

	select {
	case record := <-writer.entered:
		if !strings.Contains(record, "host.shutdown.requested") {
			t.Fatalf("unexpected shutdown event: %s", record)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown event was not emitted")
	}

	if runtimeContext.Err() != nil {
		t.Fatal("runtime cancelled before shutdown event completed")
	}

	select {
	case <-listenerClosed:
		t.Fatal("listener closed before shutdown event completed")
	default:
	}

	releaseWriter()

	select {
	case <-runtimeContext.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("runtime cancellation was not propagated")
	}

	select {
	case <-listenerClosed:
		if runtimeContext.Err() == nil {
			t.Fatal("listener closed without runtime cancellation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("listener closure was not propagated")
	}
}

func TestHostShutdownContextReleaseWithoutSignal(t *testing.T) {
	parent, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()

	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	listenerClosed := make(chan struct{})

	runtimeContext, release := newHostShutdownContext(
		parent,
		logger,
		func() {
			close(listenerClosed)
		},
	)

	release()

	if runtimeContext.Err() == nil {
		t.Fatal("released runtime context remains active")
	}

	if parent.Err() != nil {
		t.Fatal("releasing runtime context cancelled its parent")
	}

	cancelParent()

	if output.Len() != 0 {
		t.Fatal("unexpected shutdown event after context release")
	}

	select {
	case <-listenerClosed:
		t.Fatal("unexpected listener closure after context release")
	default:
	}
}

func TestHostShutdownContextRepeatedRelease(t *testing.T) {
	for _, tt := range []struct {
		name      string
		requested bool
	}{
		{name: "without shutdown signal"},
		{name: "after shutdown signal", requested: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()

			ctx, release := newHostShutdownContext(
				parent,
				slog.New(slog.DiscardHandler),
				func() {},
			)

			if tt.requested {
				cancel()

				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
					t.Fatal("shutdown cancellation timeout")
				}
			}

			release()

			done := make(chan struct{})

			go func() {
				defer close(done)
				release()
			}()

			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("repeated release blocked")
			}
		})
	}
}
