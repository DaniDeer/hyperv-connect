package host

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

const productionConfigurationFixture = `version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: acceptance

policies:
  acceptance:
    tcp: {}
    udp: {}
`

const productionTelemetryFixture = `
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

// writeProductionConfiguration creates an isolated configuration fixture.
func writeProductionConfiguration(
	t *testing.T,
	document string,
) string {
	t.Helper()

	path := filepath.Join(
		t.TempDir(),
		"production config.yaml",
	)

	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatalf("create production configuration fixture: %v", err)
	}

	return path
}

func TestLoadProductionConfigurationValid(t *testing.T) {
	tests := []struct {
		name       string
		document   string
		output     config.MetricOutput
		interval   time.Duration
		onShutdown bool
	}{
		{
			name:     "minimal authorized production configuration",
			document: productionConfigurationFixture,
			output:   config.MetricOutputNone,
		},
		{
			name: "complete telemetry configuration",
			document: productionConfigurationFixture +
				productionTelemetryFixture,
			output:     config.MetricOutputLocal,
			interval:   10 * time.Second,
			onShutdown: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeProductionConfiguration(t, test.document)

			compiled, err := loadProductionConfiguration(path)
			if err != nil {
				t.Fatalf("loadProductionConfiguration() failed: %v", err)
			}

			if compiled.Assignments().Count() != 1 {
				t.Error("compiled VM assignments were not preserved")
			}

			telemetry := compiled.Telemetry()

			if telemetry.Output() != test.output {
				t.Error("compiled telemetry output was not preserved")
			}

			if telemetry.Interval() != test.interval {
				t.Error("compiled telemetry interval was not preserved")
			}

			if telemetry.OnShutdown() != test.onShutdown {
				t.Error("compiled shutdown telemetry setting was not preserved")
			}

			want, err := config.LoadCompiled(path)
			if err != nil {
				t.Fatalf("production configuration loader failed: %v", err)
			}

			if !reflect.DeepEqual(compiled, want) {
				t.Error("acceptance altered the compiled production configuration")
			}
		})
	}
}

func TestLoadProductionConfigurationInvalid(t *testing.T) {
	tests := []struct {
		name     string
		document string
		want     error
	}{
		{
			name:     "malformed YAML",
			document: "sensitive-private-configuration: [",
			want:     errInvalidProductionConfiguration,
		},
		{
			name: "unsupported schema version",
			document: `version: 999
connections:
  virtualMachines: []
policies: {}
`,
			want: errInvalidProductionConfiguration,
		},
		{
			name: "unknown production field",
			document: productionConfigurationFixture +
				"\nsensitive-unknown-field: private-value\n",
			want: errInvalidProductionConfiguration,
		},
		{
			name: "invalid production telemetry",
			document: productionConfigurationFixture + `
telemetry:
  metrics:
    output: unsupported-private-value
`,
			want: errInvalidProductionConfiguration,
		},
		{
			name: "no authorized virtual machines",
			document: `version: 1
connections:
  virtualMachines: []
policies: {}
`,
			want: errNoAuthorizedVirtualMachines,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeProductionConfiguration(t, test.document)

			compiled, err := loadProductionConfiguration(path)

			if !errors.Is(err, test.want) {
				t.Fatalf(
					"loadProductionConfiguration() error = %v, want %v",
					err,
					test.want,
				)
			}

			if err.Error() != test.want.Error() {
				t.Error("noncanonical production configuration diagnostics")
			}

			if !reflect.DeepEqual(compiled, config.CompiledConfig{}) {
				t.Error("invalid configuration returned partial compiled settings")
			}
		})
	}
}

func TestLoadProductionConfigurationUnavailable(t *testing.T) {
	tests := []struct {
		name string
		path func(*testing.T) string
	}{
		{
			name: "empty path",
			path: func(_ *testing.T) string {
				return ""
			},
		},
		{
			name: "missing configuration",
			path: func(t *testing.T) string {
				return filepath.Join(
					t.TempDir(),
					"sensitive-missing-config.yaml",
				)
			},
		},
		{
			name: "directory instead of file",
			path: func(t *testing.T) string {
				return t.TempDir()
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled, err := loadProductionConfiguration(test.path(t))

			if !errors.Is(err, errProductionConfigurationUnavailable) {
				t.Fatalf(
					"loadProductionConfiguration() returned unexpected error: %v",
					err,
				)
			}

			if err.Error() != errProductionConfigurationUnavailable.Error() {
				t.Error("noncanonical unavailable configuration diagnostics")
			}

			if !reflect.DeepEqual(compiled, config.CompiledConfig{}) {
				t.Error("unavailable configuration returned partial compiled settings")
			}
		})
	}
}
