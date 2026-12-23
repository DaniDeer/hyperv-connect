package host

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
	"github.com/DaniDeer/hyperv-connect/internal/config"
)

func evidenceHostProfile(t *testing.T, directory string) profile.HostProfile {
	t.Helper()

	document := `
schemaVersion: 1
role: host
mode: standard
host:
  artifactDirectory: DIRECTORY
  expectedRevision: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  productionConfig: config.local.yaml
  evidence:
    consoleLog: host-acceptance.log
    fileLog: host-managed.jsonl
`

	document = strings.Replace(
		document,
		"DIRECTORY",
		strconv.Quote(directory),
		1,
	)

	validated, err := profile.Decode(
		strings.NewReader(document),
		directory,
		profile.RoleHost,
	)
	if err != nil {
		t.Fatalf("profile fixture decoding failed: %v", err)
	}

	settings, ok := validated.Host()
	if !ok {
		t.Fatal("profile fixture did not contain host settings")
	}

	if settings.ArtifactDirectory != directory {
		t.Fatal("profile fixture returned an unexpected artifact directory")
	}

	return settings
}

func evidenceLoggingSettings(
	t *testing.T,
	declared config.TelemetryConfig,
) config.LoggingSettings {
	t.Helper()

	settings, err := declared.Compile()
	if err != nil {
		t.Fatalf("production telemetry fixture compilation failed: %v", err)
	}

	return settings.Logging()
}

func TestPrepareEvidenceDestinationsValid(t *testing.T) {
	tests := []struct {
		name         string
		absolutePath bool
	}{
		{
			name: "relative_production_log_path",
		},
		{
			name:         "absolute_production_log_path",
			absolutePath: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)

			declared := acceptanceTelemetryConfig()

			if test.absolutePath {
				declared.Logging.File.Path = filepath.Join(
					directory,
					"host-managed.jsonl",
				)
			}

			logging := evidenceLoggingSettings(t, declared)

			got, err := prepareEvidenceDestinations(settings, logging)
			if err != nil {
				t.Fatalf("prepareEvidenceDestinations() failed: %v", err)
			}

			want := evidenceDestinations{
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

			if got != want {
				t.Error("prepareEvidenceDestinations() returned unexpected paths")
			}

			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatalf("ReadDir() failed: %v", err)
			}

			if len(entries) != 0 {
				t.Fatal("evidence preparation created filesystem entries")
			}
		})
	}
}

func TestPrepareEvidenceDestinationsInvalid(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*profile.HostProfile, *config.TelemetryConfig)
		want      error
	}{
		{
			name: "zero_host_settings",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				*p = profile.HostProfile{}
			},
			want: errInvalidEvidenceWorkingDirectory,
		},
		{
			name: "relative_artifact_directory",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.ArtifactDirectory = "artifacts"
			},
			want: errInvalidEvidenceWorkingDirectory,
		},
		{
			name: "empty_console_filename",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.Evidence.ConsoleLog = ""
			},
			want: errInvalidEvidenceDestination,
		},
		{
			name: "empty_file_filename",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.Evidence.FileLog = ""
			},
			want: errInvalidEvidenceDestination,
		},
		{
			name: "console_parent_traversal",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.Evidence.ConsoleLog = filepath.Join(
					"..",
					"outside.log",
				)
			},
			want: errInvalidEvidenceDestination,
		},
		{
			name: "file_subdirectory",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.Evidence.FileLog = filepath.Join(
					"nested",
					"managed.jsonl",
				)
			},
			want: errInvalidEvidenceDestination,
		},
		{
			name: "absolute_console_filename",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.Evidence.ConsoleLog = filepath.Join(
					p.ArtifactDirectory,
					"console.log",
				)
			},
			want: errInvalidEvidenceDestination,
		},
		{
			name: "disabled_managed_logging",
			configure: func(_ *profile.HostProfile, c *config.TelemetryConfig) {
				c.Logging.File = nil
			},
			want: errFileEvidenceUnavailable,
		},
		{
			name: "managed_path_mismatch",
			configure: func(_ *profile.HostProfile, c *config.TelemetryConfig) {
				c.Logging.File.Path = "different.jsonl"
			},
			want: errManagedEvidencePathMismatch,
		},
		{
			name: "identical_evidence_destinations",
			configure: func(p *profile.HostProfile, c *config.TelemetryConfig) {
				p.Evidence.FileLog = p.Evidence.ConsoleLog
				c.Logging.File.Path = p.Evidence.FileLog
			},
			want: errEvidenceDestinationCollision,
		},
		{
			name: "case_variant_evidence_destinations",
			configure: func(p *profile.HostProfile, c *config.TelemetryConfig) {
				p.Evidence.FileLog = strings.ToUpper(p.Evidence.ConsoleLog)
				c.Logging.File.Path = p.Evidence.FileLog
			},
			want: errEvidenceDestinationCollision,
		},
		{
			name: "missing_artifact_directory",
			configure: func(p *profile.HostProfile, _ *config.TelemetryConfig) {
				p.ArtifactDirectory = filepath.Join(
					p.ArtifactDirectory,
					"missing",
				)
			},
			want: errEvidenceParentUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)
			declared := acceptanceTelemetryConfig()

			test.configure(&settings, &declared)

			logging := evidenceLoggingSettings(t, declared)

			got, err := prepareEvidenceDestinations(settings, logging)

			assertEvidenceDestinationError(t, err, test.want)

			if got != (evidenceDestinations{}) {
				t.Error("preparation returned partially validated destinations")
			}

			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatalf("ReadDir() failed: %v", err)
			}

			if len(entries) != 0 {
				t.Fatal("failed preparation created filesystem entries")
			}
		})
	}
}

func TestPrepareEvidenceDestinationsExisting(t *testing.T) {
	tests := []struct {
		name     string
		filename string
	}{
		{
			name:     "existing_console_evidence",
			filename: "host-acceptance.log",
		},
		{
			name:     "existing_managed_file_evidence",
			filename: "host-managed.jsonl",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			settings := evidenceHostProfile(t, directory)

			existing := filepath.Join(directory, test.filename)

			if err := os.Mkdir(existing, 0o700); err != nil {
				t.Fatalf("Mkdir() failed: %v", err)
			}

			logging := evidenceLoggingSettings(
				t,
				acceptanceTelemetryConfig(),
			)

			got, err := prepareEvidenceDestinations(settings, logging)

			assertEvidenceDestinationError(
				t,
				err,
				errEvidenceDestinationExists,
			)

			if got != (evidenceDestinations{}) {
				t.Error("preparation returned partially validated destinations")
			}

			info, err := os.Stat(existing)
			if err != nil {
				t.Fatalf("Stat() failed: %v", err)
			}

			if !info.IsDir() {
				t.Fatal("existing destination was modified")
			}

			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatalf("ReadDir() failed: %v", err)
			}

			if len(entries) != 1 || entries[0].Name() != test.filename {
				t.Fatal("failed preparation modified filesystem entries")
			}
		})
	}
}
