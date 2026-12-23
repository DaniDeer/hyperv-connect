package host

import (
	"errors"
	"log/slog"

	"github.com/DaniDeer/hyperv-connect/internal/config"
)

var (
	errConsoleEvidenceUnavailable = errors.New(
		"host preflight: console evidence unavailable",
	)

	errFileEvidenceUnavailable = errors.New(
		"host preflight: managed file evidence unavailable",
	)

	errLocalMetricsUnavailable = errors.New(
		"host preflight: local metrics unavailable",
	)

	errPeriodicMetricsUnavailable = errors.New(
		"host preflight: periodic metrics unavailable",
	)

	errShutdownMetricsUnavailable = errors.New(
		"host preflight: shutdown metrics unavailable",
	)
)

// validateTelemetryPrerequisites evaluates acceptance-specific
// requirements using already compiled production settings.
//
// It does not acquire logging or telemetry resources.
func validateTelemetryPrerequisites(
	settings config.TelemetrySettings,
) error {
	logging := settings.Logging()

	if !logging.ConsoleEnabled() ||
		logging.ConsoleLevel() > slog.LevelInfo {
		return errConsoleEvidenceUnavailable
	}

	if !logging.FileEnabled() ||
		logging.FileLevel() > slog.LevelInfo {
		return errFileEvidenceUnavailable
	}

	if settings.Output() != config.MetricOutputLocal {
		return errLocalMetricsUnavailable
	}

	if settings.Interval() <= 0 {
		return errPeriodicMetricsUnavailable
	}

	if !settings.OnShutdown() {
		return errShutdownMetricsUnavailable
	}

	return nil
}
