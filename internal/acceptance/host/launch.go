package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/artifact"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/process"
)

const hostConnectorFilename = "hyperv-connect-host.exe"

var (
	errHostArtifactDirectoryMismatch = errors.New(
		"host launch: artifact directory mismatch",
	)

	errHostLaunchUnavailable = errors.New(
		"host launch: process acquisition unavailable",
	)

	errConsoleEvidenceCloseFailure = errors.New(
		"host launch: console evidence close failed",
	)
)

// hostProcess owns the connector process and console evidence.
type hostProcess struct {
	process   *process.Process
	console   *os.File
	closeOnce sync.Once
	closeErr  error
}

type hostProcessStarter func(process.Spec) (*process.Process, error)

// startHostConnector launches the previously qualified connector.
func startHostConnector(
	preflight hostPreflight,
	verified artifact.VerifiedHostArtifacts,
) (*hostProcess, error) {
	return startHostConnectorWith(
		preflight,
		verified.Directory(),
		verified.Revalidate,
		process.Start,
	)
}

func startHostConnectorWith(
	preflight hostPreflight,
	artifactDirectory string,
	revalidate func(string) error,
	start hostProcessStarter,
) (*hostProcess, error) {
	workingDirectory := preflight.evidence.workingDirectory

	if !isCleanAbsolutePath(workingDirectory) ||
		artifactDirectory != workingDirectory {
		return nil, errHostArtifactDirectoryMismatch
	}

	if revalidate == nil || start == nil {
		return nil, errHostLaunchUnavailable
	}

	if filepath.Dir(preflight.productionConfigPath) != workingDirectory {
		return nil, errProductionConfigurationUnavailable
	}

	if err := revalidateProductionConfiguration(preflight); err != nil {
		return nil, err
	}

	if err := revalidate(hostConnectorFilename); err != nil {
		return nil, err
	}

	if filepath.Dir(preflight.evidence.consolePath) != workingDirectory ||
		filepath.Dir(preflight.evidence.filePath) != workingDirectory {
		return nil, errInvalidEvidenceDestination
	}

	logging := preflight.configuration.Telemetry().Logging()

	if err := validateManagedEvidencePath(
		workingDirectory,
		preflight.evidence.filePath,
		logging.FilePath(),
	); err != nil {
		return nil, err
	}

	if err := validateDistinctEvidenceDestinations(
		preflight.evidence.consolePath,
		preflight.evidence.filePath,
	); err != nil {
		return nil, err
	}

	if err := validateEvidenceDestination(
		preflight.evidence.filePath,
	); err != nil {
		return nil, err
	}

	if err := validateHostExitEvidenceDestination(preflight.evidence); err != nil {
		return nil, err
	}

	if err := validateHostReportDestinations(preflight.evidence, false); err != nil {
		return nil, err
	}

	console, err := acquireConsoleEvidence(
		preflight.evidence.consolePath,
	)
	if err != nil {
		return nil, err
	}

	owned, err := start(process.Spec{
		Executable: filepath.Join(
			workingDirectory,
			hostConnectorFilename,
		),
		Arguments: []string{
			"-config",
			preflight.productionConfigPath,
			"-enable-external-tcp-test",
		},
		WorkingDirectory: workingDirectory,
		Output:           console,
	})

	if err != nil {
		// Preserve the primary launch failure and the
		// acquired evidence file.
		_ = console.Close()

		return nil, err
	}

	if owned == nil {
		_ = console.Close()

		return nil, errHostLaunchUnavailable
	}

	return &hostProcess{
		process: owned,
		console: console,
	}, nil
}

// wait observes connector exit and releases console evidence
// after process completion, not after a cancelled wait.
func (p *hostProcess) wait(
	ctx context.Context,
) (process.ExitResult, error) {
	if p == nil || p.process == nil || p.console == nil {
		return process.ExitResult{}, errHostLaunchUnavailable
	}

	result, err := p.process.Wait(ctx)

	select {
	case <-p.process.Done():
		p.closeOnce.Do(func() {
			if closeErr := p.console.Close(); closeErr != nil {
				p.closeErr = errConsoleEvidenceCloseFailure
			}
		})

		if err == nil && p.closeErr != nil {
			return result, p.closeErr
		}

	default:
		// The process may still be running after a
		// cancelled or expired wait.
	}

	return result, err
}
