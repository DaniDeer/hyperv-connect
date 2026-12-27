package host

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/receipt"
)

func nativeHostTestAdapters(
	t *testing.T,
	calls *[]string,
) hostNativeAdapters {
	t.Helper()

	return hostNativeAdapters{
		input: func(file *os.File) (operator.ByteInput, error) {
			if file != os.Stdin {
				t.Fatal("incorrect native input stream")
			}

			*calls = append(*calls, "input")

			return func(context.Context, <-chan struct{}) (byte, error) {
				t.Fatal("unexpected operator input")
				return 0, nil
			}, nil
		},
		output: func(file *os.File) (operator.LineOutput, error) {
			if file != os.Stdout {
				t.Fatal("incorrect receipt output stream")
			}

			*calls = append(*calls, "output")

			return func(context.Context, <-chan struct{}, string) error {
				t.Fatal("unexpected receipt publication")
				return nil
			}, nil
		},
		instructions: func(file *os.File) (operator.InstructionOutput, error) {
			if file != os.Stderr {
				t.Fatal("incorrect instruction output stream")
			}

			*calls = append(*calls, "instructions")

			return func(context.Context, <-chan struct{}, string) error {
				t.Fatal("unexpected operator instruction")
				return nil
			}, nil
		},
	}
}

func TestNativeHostHandlerBindingValid(t *testing.T) {
	var calls []string

	operations, err := newNativeHostAcceptanceOperations(
		os.Stdin, os.Stdout, os.Stderr,
		nativeHostTestAdapters(t, &calls),
	)

	if err != nil || !operations.valid() ||
		!slices.Equal(calls, []string{"input", "output", "instructions"}) {
		t.Fatalf("native binding: calls=%v err=%v", calls, err)
	}

	runID, err := operations.newRunID()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := receipt.Encode(receipt.Receipt{
		Kind:  receipt.ShutdownAuthorized,
		RunID: runID,
	}); err != nil {
		t.Fatalf("native binding returned invalid run identity: %v", err)
	}

	if _, err := operations.preflight(profile.HostProfile{}); err == nil {
		t.Fatal("native preflight accepted invalid profile")
	}

	if _, err := operations.verifyArtifacts("", "invalid"); err == nil {
		t.Fatal("native artifact verification accepted invalid identity")
	}

	owned, destinations := ownedShutdownFixture(t)

	err = operations.runRuntime(
		t.Context(), profile.ModeStandard,
		runID, owned, destinations,
	)

	if !errors.Is(err, errHostTerminationProcessExited) {
		t.Fatalf("bound runtime error: %v", err)
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("bound runtime did not release console evidence")
	}
}

func TestNativeHostHandlerAdapterFailure(t *testing.T) {
	expected := errors.New("native operator acquisition failed")

	for _, phase := range []string{"input", "output", "instructions"} {
		t.Run(phase, func(t *testing.T) {
			var calls []string
			adapters := nativeHostTestAdapters(t, &calls)

			switch phase {
			case "input":
				adapters.input = func(*os.File) (operator.ByteInput, error) {
					return nil, expected
				}
			case "output":
				adapters.output = func(*os.File) (operator.LineOutput, error) {
					return nil, expected
				}
			case "instructions":
				adapters.instructions = func(*os.File) (operator.InstructionOutput, error) {
					return nil, expected
				}
			}

			operations, err := newNativeHostAcceptanceOperations(
				os.Stdin, os.Stdout, os.Stderr, adapters,
			)

			if !errors.Is(err, expected) || operations.valid() {
				t.Fatalf("adapter failure %s: %v", phase, err)
			}
		})
	}
}

func TestNativeHostHandlerMissingStreams(t *testing.T) {
	for _, streams := range [][3]*os.File{
		{nil, os.Stdout, os.Stderr},
		{os.Stdin, nil, os.Stderr},
		{os.Stdin, os.Stdout, nil},
		{os.Stdin, os.Stdout, os.Stdout},
	} {
		var calls []string

		operations, err := newNativeHostAcceptanceOperations(
			streams[0], streams[1], streams[2],
			nativeHostTestAdapters(t, &calls),
		)

		if err == nil || operations.valid() || len(calls) != 0 {
			t.Fatalf("invalid streams: calls=%v err=%v", calls, err)
		}
	}
}

func TestNativeHostHandlerCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := Run(
		ctx, profile.ModeStandard, profile.HostProfile{},
		nil, nil, nil,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled native host handler: %v", err)
	}
}

func TestNativeHostGuestInstructions(t *testing.T) {
	for _, mode := range []profile.Mode{
		profile.ModeStandard, profile.ModeCapacity,
	} {
		t.Run(string(mode), func(t *testing.T) {
			done := make(chan struct{})
			var lines []string

			err := publishHostGuestInstructions(
				t.Context(), done, mode,
				func(ctx context.Context, observed <-chan struct{}, line string) error {
					deadline, bounded := ctx.Deadline()

					if !bounded ||
						time.Until(deadline) > hostGuestAnnouncementTimeout ||
						observed != done {
						t.Fatal("instruction lost bounded process context")
					}

					if strings.HasPrefix(line, receipt.Version+" ") ||
						!strings.HasSuffix(line, "\n") ||
						len(line) > receipt.MaxLineBytes+1 {
						t.Fatalf("invalid instruction: %q", line)
					}

					lines = append(lines, line)

					return nil
				},
			)

			if err != nil || len(lines) == 0 {
				t.Fatalf("operator instructions: %v", err)
			}

			document := strings.Join(lines, "")

			for _, required := range []string{
				"guest",
				string(mode),
				"SHUTDOWN-AUTHORIZED",
				"SHUTDOWN-READY",
				"HOST-STOPPED",
				"GUEST-ACCEPTED",
			} {
				if !strings.Contains(document, required) {
					t.Fatalf("missing operator instruction: %s", required)
				}
			}
		})
	}
}

func TestNativeHostGuestInstructionsFailure(t *testing.T) {
	expected := errors.New("operator instruction failed")
	calls := 0

	err := publishHostGuestInstructions(
		t.Context(), make(chan struct{}), profile.ModeStandard,
		func(context.Context, <-chan struct{}, string) error {
			calls++
			return expected
		},
	)

	if !errors.Is(err, expected) || calls != 1 {
		t.Fatalf("instruction failure: calls=%d err=%v", calls, err)
	}
}

func TestNativeHostGuestInstructionsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	calls := 0

	err := publishHostGuestInstructions(
		ctx, make(chan struct{}), profile.ModeCapacity,
		func(context.Context, <-chan struct{}, string) error {
			calls++
			cancel()
			return nil
		},
	)

	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("instruction cancellation: calls=%d err=%v", calls, err)
	}
}

func TestNativeHostGuestInstructionsProcessExit(t *testing.T) {
	done := make(chan struct{})
	close(done)

	err := publishHostGuestInstructions(
		t.Context(), done, profile.ModeStandard,
		func(context.Context, <-chan struct{}, string) error {
			t.Fatal("instructions published after process exit")
			return nil
		},
	)

	if !errors.Is(err, errHostTerminationProcessExited) {
		t.Fatalf("instruction process exit: %v", err)
	}
}
