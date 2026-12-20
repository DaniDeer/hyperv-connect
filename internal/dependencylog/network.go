package dependencylog

import (
	"log/slog"

	"github.com/sirupsen/logrus"
	gvisorlog "gvisor.dev/gvisor/pkg/log"
)

// installNetworkDiagnostics configures process-wide
// diagnostics for the external networking libraries.
//
// The host composition root must call it once, before
// starting network producers.
//
// The returned function disables diagnostic delivery and
// waits for active calls to finish. It does not release the
// borrowed logger or restore uncontrolled upstream output.
//
// The configured upstream adapters remain installed for
// the remaining host process lifetime.
func installNetworkDiagnostics(logger *slog.Logger) func() {
	logrusReporter := newReporter(
		logger,
		"gvisor-tap-vsock",
	)

	gvisorReporter := newReporter(
		logger,
		"gvisor",
	)

	configureLogrus(
		logrus.StandardLogger(),
		logrusReporter,
	)

	gvisorlog.SetTarget(&gvisorEmitter{
		reporter: gvisorReporter,
	})

	return func() {
		logrusReporter.stop()
		gvisorReporter.stop()
	}
}
