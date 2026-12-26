package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

func TestHostLaunchHelper(t *testing.T) {
	for _, argument := range os.Args {
		switch argument {
		case "--host-launch-success":
			if _, err := fmt.Fprintln(os.Stdout, "host.started"); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(os.Stderr, "host.diagnostic")
			return

		case "--host-launch-running":
			time.Sleep(time.Minute)
			t.Fatal("fixture process was not terminated")
		}
	}
}

// launchTestProcess exercises the actual shared process lifecycle
// using the test executable instead of requiring a Hyper-V host.
func launchTestProcess(
	t *testing.T,
	spec process.Spec,
	mode string,
) (*process.Process, error) {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}

	spec.Executable = executable
	spec.Arguments = []string{
		"-test.run=^TestHostLaunchHelper$",
		"--",
		mode,
	}

	return process.Start(spec)
}

func registerHostLaunchCleanup(t *testing.T, owned *hostProcess) {
	t.Helper()

	t.Cleanup(func() {
		if err := owned.process.Kill(); err != nil {
			t.Errorf("terminate fixture process: %v", err)
		}

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := owned.wait(ctx); err != nil {
			t.Errorf("observe fixture exit: %v", err)
		}
	})
}

func TestStartHostConnectorValid(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	var acquired *os.File
	var operations []string

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(filename string) error {
			operations = append(operations, "revalidate")

			if filename != "hyperv-connect-host.exe" {
				t.Errorf("unexpected executable revalidation: %s", filename)
			}

			return nil
		},
		func(spec process.Spec) (*process.Process, error) {
			operations = append(operations, "start")
			acquired = spec.Output

			expectedArguments := []string{
				"-config",
				preflight.productionConfigPath,
				"-enable-external-tcp-test",
			}

			if spec.Executable != filepath.Join(
				directory,
				"hyperv-connect-host.exe",
			) {
				t.Error("unexpected connector executable")
			}

			if spec.WorkingDirectory != directory {
				t.Error("unexpected connector working directory")
			}

			if !reflect.DeepEqual(spec.Arguments, expectedArguments) {
				t.Errorf("unexpected connector arguments: %v", spec.Arguments)
			}

			if acquired == nil ||
				acquired.Name() != preflight.evidence.consolePath {
				t.Fatal("unexpected console evidence handle")
			}

			return launchTestProcess(t, spec, "--host-launch-success")
		},
	)

	if err != nil {
		t.Fatalf("startHostConnectorWith() failed: %v", err)
	}

	if owned == nil || owned.process == nil {
		t.Fatal("missing owned host process")
	}

	registerHostLaunchCleanup(t, owned)

	if !reflect.DeepEqual(
		operations,
		[]string{"revalidate", "start"},
	) {
		t.Errorf("unexpected launch operations: %v", operations)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	result, err := owned.wait(ctx)
	if err != nil || !result.Successful {
		t.Fatalf("unexpected host exit result: %+v, %v", result, err)
	}

	if _, err := acquired.Stat(); err == nil {
		t.Error("console evidence handle was not released")
	}

	repeated, err := owned.wait(ctx)
	if err != nil || repeated != result {
		t.Errorf("repeated host wait = %+v, %v", repeated, err)
	}

	content, err := os.ReadFile(preflight.evidence.consolePath)
	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range []string{
		"host.started",
		"host.diagnostic",
	} {
		if !strings.Contains(string(content), expected) {
			t.Errorf("missing host evidence: %q", expected)
		}
	}
}

func TestStartHostConnectorRejected(t *testing.T) {
	revalidationFailure := errors.New("synthetic artifact revalidation failure")

	tests := []struct {
		name     string
		mismatch bool
		changed  bool
		managed  bool
		artifact error
		want     error
	}{
		{
			name:     "artifact directory mismatch",
			mismatch: true,
			want:     errHostArtifactDirectoryMismatch,
		},
		{
			name:    "changed production configuration",
			changed: true,
			want:    errProductionConfigurationChanged,
		},
		{
			name:     "artifact revalidation failure",
			artifact: revalidationFailure,
			want:     revalidationFailure,
		},
		{
			name:    "existing managed evidence",
			managed: true,
			want:    errEvidenceDestinationExists,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			preflight, directory, document :=
				configurationRevalidationFixture(t)

			if test.changed {
				writeHostPreflightConfiguration(
					t,
					directory,
					document+"\n# modified\n",
				)
			}

			if test.managed {
				if err := os.WriteFile(
					preflight.evidence.filePath,
					[]byte("existing evidence"),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
			}

			if test.mismatch {
				directory = filepath.Join(directory, "other")
			}

			calls := 0

			owned, err := startHostConnectorWith(
				preflight,
				directory,
				func(_ string) error {
					return test.artifact
				},
				func(_ process.Spec) (*process.Process, error) {
					calls++
					return nil, process.ErrStartFailed
				},
			)

			if !errors.Is(err, test.want) {
				t.Errorf(
					"startHostConnectorWith() error = %v, want %v",
					err,
					test.want,
				)
			}

			if owned != nil || calls != 0 {
				t.Error("invalid launch acquired a process")
			}

			if _, err := os.Lstat(preflight.evidence.consolePath); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Error("invalid launch acquired console evidence")
			}
		})
	}
}

func TestStartHostConnectorProcessFailure(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	var acquired *os.File

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(_ string) error {
			return nil
		},
		func(spec process.Spec) (*process.Process, error) {
			acquired = spec.Output
			return nil, process.ErrStartFailed
		},
	)

	if !errors.Is(err, process.ErrStartFailed) {
		t.Errorf("unexpected launch error: %v", err)
	}

	if owned != nil {
		t.Error("failed start returned an owned process")
	}

	if acquired == nil {
		t.Fatal("console evidence was not acquired")
	}

	if _, err := acquired.Stat(); err == nil {
		t.Error("failed start did not release console evidence handle")
	}

	if _, err := os.Stat(preflight.evidence.consolePath); err != nil {
		t.Error("failed start did not preserve acquired evidence")
	}
}

func TestHostProcessCancelledWait(t *testing.T) {
	preflight, directory, _ := configurationRevalidationFixture(t)

	var acquired *os.File

	owned, err := startHostConnectorWith(
		preflight,
		directory,
		func(_ string) error {
			return nil
		},
		func(spec process.Spec) (*process.Process, error) {
			acquired = spec.Output
			return launchTestProcess(t, spec, "--host-launch-running")
		},
	)
	if err != nil {
		t.Fatalf("startHostConnectorWith() failed: %v", err)
	}

	registerHostLaunchCleanup(t, owned)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := owned.wait(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("unexpected cancelled wait error: %v", err)
	}

	if _, err := acquired.Stat(); err != nil {
		t.Error("cancelled wait released active console evidence")
	}

	if err := owned.process.Kill(); err != nil {
		t.Fatal(err)
	}

	exitContext, exitCancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer exitCancel()

	result, err := owned.wait(exitContext)
	if err != nil || result.Successful {
		t.Errorf("unexpected forced exit result: %+v, %v", result, err)
	}

	if _, err := acquired.Stat(); err == nil {
		t.Error("terminated process retained console evidence handle")
	}
}
