package process_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

type processStreamSliceWriter []byte

func (writer processStreamSliceWriter) Write(
	data []byte,
) (int, error) {
	return len(data), nil
}

type processStreamFailingWriter struct{}

func (processStreamFailingWriter) Write(
	_ []byte,
) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestProcessStreamsTypedNilSliceWriter(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	var writer processStreamSliceWriter

	spec.Stdout = writer

	owned, err := process.StartWithStreams(spec)

	if owned != nil || !errors.Is(err, process.ErrInvalidSpec) {
		t.Fatalf(
			"unexpected acquisition: process=%v error=%v",
			owned,
			err,
		)
	}
}

func TestProcessStreamsClosedFiles(t *testing.T) {
	for _, stream := range []string{
		"stdin",
		"stdout",
		"stderr",
	} {
		t.Run(stream, func(t *testing.T) {
			spec := processStreamsFixture(t, "output")

			file, err := os.CreateTemp(
				spec.WorkingDirectory,
				"closed-*",
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := file.Close(); err != nil {
				t.Fatal(err)
			}

			switch stream {
			case "stdin":
				spec.Stdin = file
			case "stdout":
				spec.Stdout = file
			case "stderr":
				spec.Stderr = file
			}

			owned, err := process.StartWithStreams(spec)

			if owned != nil ||
				!errors.Is(err, process.ErrInvalidSpec) {
				t.Fatalf(
					"unexpected acquisition: process=%v error=%v",
					owned,
					err,
				)
			}
		})
	}
}

func TestProcessStreamsWriterFailure(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	spec.Stdout = processStreamFailingWriter{}

	owned, err := process.StartWithStreams(spec)
	if err != nil {
		t.Fatal(err)
	}

	if owned == nil {
		t.Fatal("missing process ownership")
	}

	t.Cleanup(func() {
		if err := owned.Kill(); err != nil {
			t.Errorf("terminate child: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.Wait(ctx); !errors.Is(
			err,
			process.ErrWaitFailed,
		) {
			t.Errorf("unexpected terminal wait error: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.Wait(ctx)

	if !errors.Is(err, process.ErrWaitFailed) {
		t.Fatalf("unexpected wait error: %v", err)
	}

	if result != (process.ExitResult{}) {
		t.Fatalf("unexpected verified exit: %+v", result)
	}

	select {
	case <-owned.Done():
	default:
		t.Fatal("terminal wait failure was not published")
	}
}

func TestProcessStreamsDiscardOutput(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	spec.Stdout = io.Discard
	spec.Stderr = io.Discard

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful || result.Code != 0 {
		t.Fatalf("unexpected process exit: %+v", result)
	}
}

func TestProcessStreamsSharedWriter(t *testing.T) {
	spec := processStreamsFixture(t, "output")

	var output bytes.Buffer

	spec.Stdout = &output
	spec.Stderr = &output

	owned := startProcessStreamsFixture(t, spec)

	result := waitProcessStreamsFixture(t, owned)

	if !result.Successful || result.Code != 0 {
		t.Fatalf("unexpected process exit: %+v", result)
	}

	if !bytes.Contains(output.Bytes(), []byte("native stdout")) ||
		!bytes.Contains(output.Bytes(), []byte("native stderr")) {
		t.Fatalf("incomplete shared output: %q", output.String())
	}
}

func TestProcessStreamsRepeatedExitObservation(t *testing.T) {
	spec := processStreamsFixture(t, "failure")

	owned := startProcessStreamsFixture(t, spec)

	first := waitProcessStreamsFixture(t, owned)
	second := waitProcessStreamsFixture(t, owned)

	if first != second || second.Successful || second.Code != 7 {
		t.Fatalf(
			"inconsistent exit observation: first=%+v second=%+v",
			first,
			second,
		)
	}
}
