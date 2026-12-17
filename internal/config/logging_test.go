package config

import (
	"log/slog"
	"strings"
	"testing"
)

func TestLoggingSettingsZeroValue(t *testing.T) {
	var settings LoggingSettings

	if !settings.ConsoleEnabled() ||
		settings.ConsoleLevel() != slog.LevelInfo ||
		settings.FileEnabled() ||
		settings.FilePath() != "" ||
		settings.FileLevel() != slog.LevelInfo {
		t.Fatal("unexpected default logging settings")
	}
}

func TestCompiledLoggingConfiguration(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		want      LoggingSettings
		wantError bool
	}{
		{
			name: "omitted logging",
		},
		{
			name: "empty logging",
			yaml: "telemetry:\n  logging: {}\n",
		},
		{
			name: "explicit console defaults",
			yaml: `telemetry:
  logging:
    console:
      enabled: true
      level: info
`,
		},
		{
			name: "debug console",
			yaml: `telemetry:
  logging:
    console:
      level: debug
`,
			want: LoggingSettings{
				consoleLevel: slog.LevelDebug,
			},
		},
		{
			name: "warn console",
			yaml: `telemetry:
  logging:
    console:
      level: warn
`,
			want: LoggingSettings{
				consoleLevel: slog.LevelWarn,
			},
		},
		{
			name: "error console",
			yaml: `telemetry:
  logging:
    console:
      level: error
`,
			want: LoggingSettings{
				consoleLevel: slog.LevelError,
			},
		},
		{
			name: "console and file defaults",
			yaml: `telemetry:
  logging:
    file:
      path: missing-directory/host.jsonl
`,
			want: LoggingSettings{
				filePath: "missing-directory/host.jsonl",
			},
		},
		{
			name: "independent sink levels",
			yaml: `telemetry:
  logging:
    console:
      level: warn
    file:
      path: host.jsonl
      level: debug
`,
			want: LoggingSettings{
				consoleLevel: slog.LevelWarn,
				filePath:     "host.jsonl",
				fileLevel:    slog.LevelDebug,
			},
		},
		{
			name: "file only",
			yaml: `telemetry:
  logging:
    console:
      enabled: false
    file:
      path: host.jsonl
`,
			want: LoggingSettings{
				consoleDisabled: true,
				filePath:        "host.jsonl",
			},
		},
		{
			name: "all outputs disabled",
			yaml: `telemetry:
  logging:
    console:
      enabled: false
`,
			wantError: true,
		},
		{
			name: "invalid console level",
			yaml: `telemetry:
  logging:
    console:
      level: verbose
`,
			wantError: true,
		},
		{
			name: "invalid file level",
			yaml: `telemetry:
  logging:
    file:
      path: host.jsonl
      level: trace
`,
			wantError: true,
		},
		{
			name: "missing file path",
			yaml: `telemetry:
  logging:
    file: {}
`,
			wantError: true,
		},
		{
			name: "blank file path",
			yaml: `telemetry:
  logging:
    file:
      path: "   "
`,
			wantError: true,
		},
		{
			name: "unknown logging field",
			yaml: `telemetry:
  logging:
    exporter: external
`,
			wantError: true,
		},
		{
			name: "unknown file policy",
			yaml: `telemetry:
  logging:
    file:
      path: host.jsonl
      rotation: custom
`,
			wantError: true,
		},
		{
			name:      "null logging",
			yaml:      "telemetry:\n  logging: null\n",
			wantError: true,
		},
		{
			name:      "null file",
			yaml:      "telemetry:\n  logging:\n    file: null\n",
			wantError: true,
		},
		{
			name: "null console switch",
			yaml: `telemetry:
  logging:
    console:
      enabled: null
`,
			wantError: true,
		},
		{
			name: "local metrics with default logging",
			yaml: `telemetry:
  metrics:
    output: local
    onShutdown: true
`,
		},
		{
			name: "local metrics filtered by console",
			yaml: `telemetry:
  logging:
    console:
      level: warn
  metrics:
    output: local
    onShutdown: true
`,
			wantError: true,
		},
		{
			name: "local metrics accepted by file",
			yaml: `telemetry:
  logging:
    console:
      level: error
    file:
      path: host.jsonl
      level: info
  metrics:
    output: local
    onShutdown: true
`,
			want: LoggingSettings{
				consoleLevel: slog.LevelError,
				filePath:     "host.jsonl",
			},
		},
		{
			name: "local metrics filtered by all sinks",
			yaml: `telemetry:
  logging:
    console:
      level: warn
    file:
      path: host.jsonl
      level: error
  metrics:
    output: local
    onShutdown: true
`,
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			compiled, err := DecodeCompiled(
				strings.NewReader(
					minimalCompiledConfig + tc.yaml,
				),
			)

			if tc.wantError {
				if err == nil {
					t.Fatal("invalid configuration accepted")
				}

				if compiled.Telemetry() != (TelemetrySettings{}) {
					t.Fatal("invalid configuration returned settings")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			got := compiled.Telemetry().Logging()

			if got != tc.want {
				t.Fatalf("unexpected logging settings: %+v", got)
			}

			if compiled.Assignments().Count() != 0 {
				t.Fatal("logging changed VM authorization")
			}
		})
	}
}

func TestLoggingFilePathRejectsNullByte(t *testing.T) {
	_, err := (LoggingConfig{
		File: &FileLoggingConfig{
			Path: "host\x00.jsonl",
		},
	}).Compile()

	if err == nil {
		t.Fatal("invalid path accepted")
	}
}

func TestCompiledLoggingSettingsIndependent(t *testing.T) {
	enabled := false

	cfg := LoggingConfig{
		Console: ConsoleLoggingConfig{
			Enabled: &enabled,
		},
		File: &FileLoggingConfig{
			Path:  "first.jsonl",
			Level: "debug",
		},
	}

	settings, err := cfg.Compile()
	if err != nil {
		t.Fatal(err)
	}

	enabled = true
	cfg.File.Path = "second.jsonl"
	cfg.File.Level = "error"

	if settings.ConsoleEnabled() ||
		!settings.FileEnabled() ||
		settings.FilePath() != "first.jsonl" ||
		settings.FileLevel() != slog.LevelDebug {
		t.Fatal("compiled settings changed after compilation")
	}
}
