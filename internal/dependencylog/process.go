package dependencylog

import "log/slog"

// InstallProcessDiagnostics installs the process-owned
// diagnostic adapters for external libraries.
//
// The host composition root calls this once, after acquiring
// its managed logger and before starting external producers.
//
// The returned function disables diagnostic delivery without
// releasing the borrowed logger. It is safe to call repeatedly.
func InstallProcessDiagnostics(logger *slog.Logger) func() {
	stopNetwork := installNetworkDiagnostics(logger)
	stopTelemetry := installTelemetryDiagnostics(logger)

	return func() {
		stopNetwork()
		stopTelemetry()
	}
}
