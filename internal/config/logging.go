package config

import (
	"fmt"
	"log/slog"
	"strings"
)

// LoggingConfig defines the host logging outputs.
//
// Omitted configuration enables INFO-level JSON console
// output and disables file logging.
type LoggingConfig struct {
	Console ConsoleLoggingConfig `yaml:"console"`
	File    *FileLoggingConfig   `yaml:"file"`
}

// ConsoleLoggingConfig controls console logging.
//
// Enabled defaults to true when omitted.
type ConsoleLoggingConfig struct {
	Enabled *bool  `yaml:"enabled"`
	Level   string `yaml:"level"`
}

// FileLoggingConfig enables managed file logging.
//
// The parent directory must exist when the sink is acquired.
type FileLoggingConfig struct {
	Path  string `yaml:"path"`
	Level string `yaml:"level"`
}

// LoggingSettings contains validated host logging settings.
//
// Its zero value enables INFO-level console logging
// without acquiring a file sink.
type LoggingSettings struct {
	consoleDisabled bool
	consoleLevel    slog.Level
	filePath        string
	fileLevel       slog.Level
}

func (s LoggingSettings) ConsoleEnabled() bool {
	return !s.consoleDisabled
}

func (s LoggingSettings) ConsoleLevel() slog.Level {
	return s.consoleLevel
}

func (s LoggingSettings) FileEnabled() bool {
	return s.filePath != ""
}

func (s LoggingSettings) FilePath() string {
	return s.filePath
}

func (s LoggingSettings) FileLevel() slog.Level {
	return s.fileLevel
}

func (s LoggingSettings) allowsInfo() bool {
	return (s.ConsoleEnabled() &&
		s.ConsoleLevel() <= slog.LevelInfo) ||
		(s.FileEnabled() &&
			s.FileLevel() <= slog.LevelInfo)
}

// Compile validates logging configuration without opening
// files or creating logging resources.
func (c LoggingConfig) Compile() (LoggingSettings, error) {
	consoleLevel, err := compileLoggingLevel(c.Console.Level)
	if err != nil {
		return LoggingSettings{}, fmt.Errorf(
			"console logging level: %w",
			err,
		)
	}

	settings := LoggingSettings{
		consoleLevel: consoleLevel,
	}

	if c.Console.Enabled != nil {
		settings.consoleDisabled = !*c.Console.Enabled
	}

	if c.File != nil {
		if strings.TrimSpace(c.File.Path) == "" ||
			strings.ContainsRune(c.File.Path, '\x00') {
			return LoggingSettings{}, fmt.Errorf(
				"valid logging file path required",
			)
		}

		fileLevel, err := compileLoggingLevel(c.File.Level)
		if err != nil {
			return LoggingSettings{}, fmt.Errorf(
				"file logging level: %w",
				err,
			)
		}

		settings.filePath = c.File.Path
		settings.fileLevel = fileLevel
	}

	if !settings.ConsoleEnabled() && !settings.FileEnabled() {
		return LoggingSettings{}, fmt.Errorf(
			"at least one logging output must be enabled",
		)
	}

	return settings, nil
}

func compileLoggingLevel(value string) (slog.Level, error) {
	switch value {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported logging level")
	}
}
