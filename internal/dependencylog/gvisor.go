package dependencylog

import (
	"log/slog"
	"time"

	gvisorlog "gvisor.dev/gvisor/pkg/log"
)

// gvisorEmitter adapts gVisor diagnostics without formatting
// or retaining external messages and arguments.
type gvisorEmitter struct {
	reporter *reporter
}

var _ gvisorlog.Emitter = (*gvisorEmitter)(nil)

func (e *gvisorEmitter) Emit(
	_ int,
	level gvisorlog.Level,
	_ time.Time,
	_ string,
	_ ...any,
) {
	switch level {
	case gvisorlog.Debug:
		e.reporter.report(slog.LevelDebug)

	case gvisorlog.Info:
		e.reporter.report(slog.LevelInfo)

	case gvisorlog.Warning:
		e.reporter.report(slog.LevelWarn)
	}
}
