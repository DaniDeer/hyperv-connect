package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

var (
	errHostRegressionUnavailable = errors.New(
		"host regression: execution unavailable",
	)

	errHostRegressionUnsuccessful = errors.New(
		"host regression: unsuccessful exit",
	)

	errHostRegressionUnobserved = errors.New(
		"host regression: process exit not observed",
	)
)

const (
	hostRegressionTestTimeout       = 120 * time.Second
	gatewayRegressionTestTimeout    = 180 * time.Second
	dependencyRegressionTestTimeout = 120 * time.Second
	hostRegressionObservationMargin = 15 * time.Second
)

// hostRegressionProcess represents the owned lifecycle operations
// required for one native regression executable.
type hostRegressionProcess interface {
	Done() <-chan struct{}
	Wait(context.Context) (process.ExitResult, error)
	RequestInterrupt() error
	Kill() error
}

type hostRegressionStarter func(
	process.Spec,
) (hostRegressionProcess, error)

type hostRegressionSuite struct {
	filename string
	timeout  time.Duration
}

// hostRegressionResult represents completed native regression suites.
type hostRegressionResult struct {
	completed [3]bool
}

func (r hostRegressionResult) valid() bool {
	return r.completed[0] &&
		r.completed[1] &&
		r.completed[2]
}

// runHostRegressions executes the qualified native regression artifacts.
func runHostRegressions(
	ctx context.Context,
	verified artifact.VerifiedHostArtifacts,
	output *os.File,
) (hostRegressionResult, error) {
	return runHostRegressionsWith(
		ctx,
		verified.Directory(),
		output,
		verified.Revalidate,
		func(spec process.Spec) (hostRegressionProcess, error) {
			owned, err := process.Start(spec)
			if err != nil {
				return nil, err
			}

			return owned, nil
		},
	)
}

// runHostRegressionsWith executes independently testable regression
// operations without requiring a native Windows environment.
func runHostRegressionsWith(
	ctx context.Context,
	directory string,
	output *os.File,
	revalidate func(string) error,
	start hostRegressionStarter,
) (hostRegressionResult, error) {
	if ctx == nil ||
		!isCleanAbsolutePath(directory) ||
		strings.ContainsRune(directory, '\x00') ||
		output == nil ||
		revalidate == nil ||
		start == nil {
		return hostRegressionResult{}, errHostRegressionUnavailable
	}

	if err := ctx.Err(); err != nil {
		return hostRegressionResult{}, err
	}

	if _, err := output.Stat(); err != nil {
		return hostRegressionResult{}, errHostRegressionUnavailable
	}

	suites := [...]hostRegressionSuite{
		{
			filename: "hyperv-connect-host.test.exe",
			timeout:  hostRegressionTestTimeout,
		},
		{
			filename: "hyperv-connect-gateway.test.exe",
			timeout:  gatewayRegressionTestTimeout,
		},
		{
			filename: "hyperv-connect-dependencylog.test.exe",
			timeout:  dependencyRegressionTestTimeout,
		},
	}

	var result hostRegressionResult

	for index, suite := range suites {
		if err := executeHostRegression(
			ctx,
			directory,
			output,
			suite,
			revalidate,
			start,
		); err != nil {
			return hostRegressionResult{}, err
		}

		result.completed[index] = true
	}

	if err := ctx.Err(); err != nil {
		return hostRegressionResult{}, err
	}

	return result, nil
}

// executeHostRegression establishes the artifact identity immediately
// before acquiring one owned regression process.
func executeHostRegression(
	ctx context.Context,
	directory string,
	output *os.File,
	suite hostRegressionSuite,
	revalidate func(string) error,
	start hostRegressionStarter,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := revalidate(suite.filename); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	owned, err := start(process.Spec{
		Executable: filepath.Join(directory, suite.filename),
		Arguments: []string{
			"-test.v",
			"-test.count=1",
			"-test.timeout=" + regressionTimeoutArgument(suite.timeout),
		},
		WorkingDirectory: directory,
		Output:           output,
	})
	if err != nil {
		return err
	}

	if owned == nil {
		return errHostRegressionUnavailable
	}

	termination, err := newHostTerminationWith(
		hostTerminationOperations{
			done:      owned.Done(),
			interrupt: owned.RequestInterrupt,
			wait:      owned.Wait,
			kill:      owned.Kill,
		},
	)
	if err != nil {
		return err
	}

	return observeHostRegression(
		ctx,
		termination,
		suite.timeout+hostRegressionObservationMargin,
	)
}

// regressionTimeoutArgument preserves the existing whole-second Go
// regression timeout representation.
func regressionTimeoutArgument(timeout time.Duration) string {
	switch timeout {
	case hostRegressionTestTimeout:
		return "120s"
	case gatewayRegressionTestTimeout:
		return "180s"
	default:
		return timeout.String()
	}
}

// observeHostRegression requires independently observed successful exit.
//
// Regression programs normally terminate without an interrupt.
// Incomplete observation transfers failure cleanup to the qualified
// termination component.
//
// The regression output file remains borrowed throughout execution.
func observeHostRegression(
	ctx context.Context,
	termination *hostTermination,
	timeout time.Duration,
) error {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	exit, waitErr := termination.operations.wait(bounded)

	observationErr := errors.Join(
		waitErr,
		bounded.Err(),
	)

	if !termination.exited() {
		if observationErr == nil {
			observationErr = errHostRegressionUnobserved
		}

		return errors.Join(
			observationErr,
			termination.cleanup(), //nolint:contextcheck // Failure cleanup owns independent deadlines.
		)
	}

	if observationErr != nil {
		return observationErr
	}

	if exit.Code != 0 || !exit.Successful {
		return errHostRegressionUnsuccessful
	}

	return nil
}
