package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/config"
)

const hostPreflightTelemetryFixture = `
telemetry:
  logging:
    console:
      enabled: true
      level: info
    file:
      path: host-managed.jsonl
      level: info
  metrics:
    output: local
    interval: 10s
    onShutdown: true
`

func hostPreflightProfile(
	t *testing.T,
	directory string,
) profile.HostProfile {
	t.Helper()

	settings := evidenceHostProfile(t, directory)

	if settings.ProductionConfig != "config.local.yaml" {
		t.Fatal("preflight profile fixture returned unexpected production configuration")
	}

	return settings
}

func writeHostPreflightConfiguration(
	t *testing.T,
	directory string,
	document string,
) string {
	t.Helper()

	path := filepath.Join(directory, "config.local.yaml")

	// #nosec G703 -- Writes a fixed configuration fixture inside the test-owned directory.
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatalf("write preflight configuration fixture failed: %v", err)
	}

	return path
}

func TestPrepareHostPreflightValid(t *testing.T) {
	directory := t.TempDir()
	settings := hostPreflightProfile(t, directory)

	configPath := writeHostPreflightConfiguration(
		t,
		directory,
		productionConfigurationFixture+"\n"+hostPreflightTelemetryFixture,
	)

	expectedConfiguration, err := config.LoadCompiled(configPath)
	if err != nil {
		t.Fatalf("production configuration fixture compilation failed: %v", err)
	}

	calls := 0

	got, err := prepareHostPreflight(
		settings,
		func() error {
			calls++
			return nil
		},
	)

	if err != nil {
		t.Fatalf("prepareHostPreflight() failed: %v", err)
	}

	if calls != 1 {
		t.Errorf("environment validation calls = %d, want 1", calls)
	}

	if got.productionConfigPath != configPath {
		t.Error("unexpected production configuration path")
	}

	if !reflect.DeepEqual(got.configuration, expectedConfiguration) {
		t.Error("preflight did not preserve the compiled production configuration")
	}

	if got.configuration.Assignments().Count() != 1 {
		t.Error("unexpected number of authorized virtual machines")
	}

	if got.configuration.Telemetry().Output() != config.MetricOutputLocal {
		t.Error("preflight did not preserve local metrics configuration")
	}

	wantEvidence := evidenceDestinations{
		workingDirectory: directory,
		consolePath: filepath.Join(
			directory,
			"host-acceptance.log",
		),
		filePath: filepath.Join(
			directory,
			"host-managed.jsonl",
		),
	}

	if got.evidence != wantEvidence {
		t.Error("unexpected qualified evidence destinations")
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}

	if len(entries) != 1 || entries[0].Name() != "config.local.yaml" {
		t.Fatal("preflight created unexpected runtime resources")
	}
}

func TestPrepareHostPreflightInvalid(t *testing.T) {
	validDocument := productionConfigurationFixture +
		"\n" + hostPreflightTelemetryFixture

	tests := []struct {
		name         string
		document     string
		configure    func(*profile.HostProfile)
		environment  error
		missingEnv   bool
		existingLog  bool
		wantEnvCalls int
		want         error
	}{
		{
			name: "missing_production_configuration",
			want: errProductionConfigurationUnavailable,
		},
		{
			name:     "malformed_production_configuration",
			document: "invalid: [",
			want:     errInvalidProductionConfiguration,
		},
		{
			name:     "missing_telemetry_prerequisites",
			document: productionConfigurationFixture,
			want:     errFileEvidenceUnavailable,
		},
		{
			name:         "unsupported_host_environment",
			document:     validDocument,
			environment:  errUnsupportedHostPlatform,
			wantEnvCalls: 1,
			want:         errUnsupportedHostPlatform,
		},
		{
			name:         "missing_hypervisor",
			document:     validDocument,
			environment:  errHypervisorUnavailable,
			wantEnvCalls: 1,
			want:         errHypervisorUnavailable,
		},
		{
			name:     "wrapped_management_service_failure",
			document: validDocument,
			environment: fmt.Errorf(
				"sensitive operating system details: %w",
				errHyperVManagementUnavailable,
			),
			wantEnvCalls: 1,
			want:         errHyperVManagementUnavailable,
		},
		{
			name:         "unexpected_environment_failure",
			document:     validDocument,
			environment:  errors.New("sensitive underlying environment failure"),
			wantEnvCalls: 1,
			want:         errHostEnvironmentUnavailable,
		},
		{
			name:       "missing_environment_validator",
			document:   validDocument,
			missingEnv: true,
			want:       errHostEnvironmentUnavailable,
		},
		{
			name:     "managed_evidence_path_mismatch",
			document: validDocument,
			configure: func(p *profile.HostProfile) {
				p.Evidence.FileLog = "different.jsonl"
			},
			wantEnvCalls: 1,
			want:         errManagedEvidencePathMismatch,
		},
		{
			name:         "existing_console_evidence",
			document:     validDocument,
			existingLog:  true,
			wantEnvCalls: 1,
			want:         errEvidenceDestinationExists,
		},
		{
			name:     "production_configuration_parent_traversal",
			document: validDocument,
			configure: func(p *profile.HostProfile) {
				p.ProductionConfig = filepath.Join(
					"..",
					"config.local.yaml",
				)
			},
			want: errProductionConfigurationUnavailable,
		},
		{
			name:     "absolute_production_configuration_filename",
			document: validDocument,
			configure: func(p *profile.HostProfile) {
				p.ProductionConfig = filepath.Join(
					p.ArtifactDirectory,
					"config.local.yaml",
				)
			},
			want: errProductionConfigurationUnavailable,
		},
		{
			name:     "relative_artifact_directory",
			document: validDocument,
			configure: func(p *profile.HostProfile) {
				p.ArtifactDirectory = "artifacts"
			},
			want: errInvalidEvidenceWorkingDirectory,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			settings := hostPreflightProfile(t, directory)

			expectedEntries := 0

			if test.document != "" {
				writeHostPreflightConfiguration(
					t,
					directory,
					test.document,
				)

				expectedEntries++
			}

			if test.existingLog {
				path := filepath.Join(
					directory,
					settings.Evidence.ConsoleLog,
				)

				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatalf("Mkdir() failed: %v", err)
				}

				expectedEntries++
			}

			if test.configure != nil {
				test.configure(&settings)
			}

			calls := 0

			var environment func() error

			if !test.missingEnv {
				environment = func() error {
					calls++
					return test.environment
				}
			}

			got, err := prepareHostPreflight(
				settings,
				environment,
			)

			if calls != test.wantEnvCalls {
				t.Errorf(
					"environment validation calls = %d, want %d",
					calls,
					test.wantEnvCalls,
				)
			}

			if !errors.Is(err, test.want) {
				t.Fatalf(
					"prepareHostPreflight() error = %v, want %v",
					err,
					test.want,
				)
			}

			if err.Error() != test.want.Error() {
				t.Error("noncanonical host preflight diagnostics")
			}

			if !reflect.DeepEqual(got, hostPreflight{}) {
				t.Error("preflight returned a partially validated result")
			}

			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatalf("ReadDir() failed: %v", err)
			}

			if len(entries) != expectedEntries {
				t.Error("failed preflight modified filesystem entries")
			}
		})
	}
}
