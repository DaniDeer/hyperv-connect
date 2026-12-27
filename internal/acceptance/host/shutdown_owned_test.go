package host

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/exitevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/hostevidence"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/operator"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/shutdown"
)

func ownedShutdownFixture(
	t *testing.T,
) (*hostProcess, evidenceDestinations) {
	t.Helper()

	directory := t.TempDir()

	console, err := os.CreateTemp(
		directory,
		"owned-shutdown-console-*",
	)
	if err != nil {
		t.Fatal(err)
	}

	ownedProcess, err := launchTestProcess(
		t,
		process.Spec{
			WorkingDirectory: directory,
			Output:           console,
		},
		"--host-launch-success",
	)

	if err != nil {
		_ = console.Close()
		t.Fatal(err)
	}

	owned := &hostProcess{
		process: ownedProcess,
		console: console,
	}

	registerHostLaunchCleanup(t, owned)

	ctx, cancel := context.WithTimeout(
		t.Context(),
		10*time.Second,
	)
	defer cancel()

	select {
	case <-ownedProcess.Done():
	case <-ctx.Done():
		t.Fatal("owned shutdown fixture did not exit")
	}

	destinations := evidenceDestinations{
		workingDirectory: directory,
		consolePath:      console.Name(),
		filePath: filepath.Join(
			directory,
			"managed.jsonl",
		),
	}

	return owned, destinations
}

func unusedOwnedShutdownIO(
	t *testing.T,
) (operator.ByteInput, operator.LineOutput) {
	t.Helper()

	input := func(
		context.Context,
		<-chan struct{},
	) (byte, error) {
		t.Fatal("unexpected operator input during binding")

		return 0, nil
	}

	output := func(
		context.Context,
		<-chan struct{},
		string,
	) error {
		t.Fatal("unexpected operator output during binding")

		return nil
	}

	return input, output
}

func TestOwnedHostShutdownBindingValid(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostShutdownOperations(
		owned,
		destinations,
		termination,
		input,
		output,
	)

	if err != nil || !operations.valid() {
		t.Fatalf("owned shutdown binding = %v", err)
	}

	if operations.termination != termination {
		t.Fatal("binding replaced owned termination coordinator")
	}

	if operations.termination.operations.done != owned.process.Done() {
		t.Fatal("binding lost owned process completion signal")
	}

	if _, err := owned.console.Stat(); err != nil {
		t.Fatal("binding prematurely closed console evidence")
	}

	if termination.interruptAttempted ||
		termination.cleanupStarted {
		t.Fatal("binding performed termination operations")
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	// The acquired process is already complete. The genuinely bound
	// readiness observer must reject live readiness observation.
	if _, err := operations.waitForBaseline(ctx); err == nil {
		t.Fatal("binding did not observe owned process completion")
	}

	if _, err := owned.console.Stat(); err != nil {
		t.Fatal("readiness observation closed console evidence")
	}
}

func TestOwnedHostShutdownBindingInvalidDestinations(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	reportPath, err := exitevidence.ReportPath(destinations.consolePath)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		mutate func(*evidenceDestinations)
	}{
		{
			name: "unrelated_console",
			mutate: func(d *evidenceDestinations) {
				d.consolePath = filepath.Join(
					d.workingDirectory,
					"unrelated-console.jsonl",
				)
			},
		},
		{
			name: "invalid_working_directory",
			mutate: func(d *evidenceDestinations) {
				d.workingDirectory = "."
			},
		},
		{
			name: "unrelated_file_directory",
			mutate: func(d *evidenceDestinations) {
				d.filePath = filepath.Join(
					d.workingDirectory,
					"other",
					"managed.jsonl",
				)
			},
		},
		{
			name: "identical_destinations",
			mutate: func(d *evidenceDestinations) {
				d.filePath = d.consolePath
			},
		},
		{
			name: "exit_report_collision",
			mutate: func(d *evidenceDestinations) {
				d.filePath = reportPath
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := destinations
			tc.mutate(&candidate)

			operations, err := bindOwnedHostShutdownOperations(
				owned,
				candidate,
				termination,
				input,
				output,
			)

			if err == nil || operations.valid() {
				t.Fatal("invalid evidence destinations permitted binding")
			}
		})
	}

	if _, err := owned.console.Stat(); err != nil {
		t.Fatal("rejected binding closed owned console evidence")
	}

	if termination.interruptAttempted ||
		termination.cleanupStarted {
		t.Fatal("rejected binding performed cleanup")
	}
}

func TestOwnedHostShutdownBindingUnrelatedTermination(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	unrelated := requireHostTermination(
		t,
		hostTerminationOperations{
			done:      make(chan struct{}),
			interrupt: unexpectedHostTerminationOperation(t),
			wait: func(context.Context) (process.ExitResult, error) {
				t.Fatal("unrelated process observed")
				return process.ExitResult{}, nil
			},
			kill: unexpectedHostTerminationOperation(t),
		},
	)

	operations, err := bindOwnedHostShutdownOperations(
		owned,
		destinations,
		unrelated,
		input,
		output,
	)

	if err == nil || operations.valid() {
		t.Fatal("unrelated termination coordinator permitted binding")
	}
}

func TestOwnedHostShutdownBindingMissingIO(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		input  operator.ByteInput
		output operator.LineOutput
	}{
		{nil, output},
		{input, nil},
		{nil, nil},
	} {
		operations, err := bindOwnedHostShutdownOperations(
			owned,
			destinations,
			termination,
			tc.input,
			tc.output,
		)

		if err == nil || operations.valid() {
			t.Fatal("missing operator communication permitted binding")
		}
	}
}

func TestOwnedHostShutdownBindingRealExitPublication(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostShutdownOperations(
		owned,
		destinations,
		termination,
		input,
		output,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	exit, err := owned.wait(ctx)
	if err != nil || !exit.Successful || exit.Code != 0 {
		t.Fatalf("fixture exit = %+v, %v", exit, err)
	}

	snapshot, err := evidence.ReadFinalSnapshot(
		destinations.consolePath,
	)
	if err != nil {
		t.Fatal(err)
	}

	digest := snapshot.Digest()

	if err := operations.publishExit(exit, digest); err != nil {
		t.Fatalf("bound exit evidence publication = %v", err)
	}

	reportPath, err := exitevidence.ReportPath(
		destinations.consolePath,
	)
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(reportPath) // #nosec G304 -- Test-owned temporary exit evidence.
	if err != nil {
		t.Fatal(err)
	}

	var report struct {
		SchemaVersion int    `json:"schemaVersion"`
		ExitCode      int    `json:"exitCode"`
		ConsoleSHA256 string `json:"consoleSHA256"`
	}

	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}

	if report.SchemaVersion != 1 ||
		report.ExitCode != 0 ||
		report.ConsoleSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("bound exit evidence report = %+v", report)
	}

	if err := operations.publishExit(exit, digest); err == nil {
		t.Fatal("bound exit publication replaced existing report")
	}
}

func TestOwnedHostShutdownBindingInvalidFinalEvidence(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	termination, err := newHostTermination(owned)
	if err != nil {
		t.Fatal(err)
	}

	operations, err := bindOwnedHostShutdownOperations(
		owned,
		destinations,
		termination,
		input,
		output,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		t.Context(),
		time.Second,
	)
	defer cancel()

	if _, err := owned.wait(ctx); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		destinations.filePath,
		[]byte("invalid final evidence\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	baseline := time.Now().Add(-3 * time.Second)

	expected := hostevidence.ShutdownExpectation{
		InstanceID:          "host-instance",
		VMID:                "host-vm",
		RuntimeID:           2,
		BaselineTime:        baseline,
		ReadinessAcceptedAt: baseline.Add(time.Second),
		ActiveTime:          baseline.Add(2 * time.Second),
		TCPRequests:         5,
		UDPRequests:         7,
	}

	verified, err := operations.verifyFinal(expected)

	if verified != nil || err == nil {
		t.Fatal("bound final verifier accepted invalid host evidence")
	}
}

func TestOwnedHostShutdownCancellationCleanup(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := coordinateOwnedHostShutdown(
		ctx,
		compositionRunID,
		owned,
		destinations,
		input,
		output,
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled owned shutdown = %v", err)
	}

	if result.HostEvidence().RuntimeCount() != 0 {
		t.Fatal("failed owned shutdown returned verified evidence")
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("cancelled shutdown did not release console evidence")
	}

	if _, err := os.Stat(destinations.consolePath); err != nil {
		t.Fatalf("cancelled shutdown removed evidence: %v", err)
	}
}

func TestOwnedHostShutdownInvalidBindingCleanup(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	destinations.consolePath = filepath.Join(
		destinations.workingDirectory,
		"unrelated-console.jsonl",
	)

	result, err := coordinateOwnedHostShutdown(
		t.Context(),
		compositionRunID,
		owned,
		destinations,
		input,
		output,
	)

	if err == nil || result.HostEvidence().RuntimeCount() != 0 {
		t.Fatalf("invalid owned shutdown binding = %v", err)
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("failed shutdown binding did not release console evidence")
	}
}

func TestOwnedHostShutdownInvalidRunCleanup(t *testing.T) {
	owned, destinations := ownedShutdownFixture(t)
	input, output := unusedOwnedShutdownIO(t)

	result, err := coordinateOwnedHostShutdown(
		t.Context(),
		"invalid",
		owned,
		destinations,
		input,
		output,
	)

	if !errors.Is(err, shutdown.ErrInvalidRunIdentity) ||
		result.HostEvidence().RuntimeCount() != 0 {
		t.Fatalf("invalid owned shutdown run = %v", err)
	}

	if _, err := owned.console.Stat(); err == nil {
		t.Fatal("invalid run did not release console evidence")
	}
}
