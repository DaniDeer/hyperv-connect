package dependencylog

import (
	"io"
	"log"
	"log/slog"
)

// diagnosticWriter converts external diagnostic writes into
// bounded events without inspecting or retaining their contents.
type diagnosticWriter struct {
	reporter *reporter
	level    slog.Level
}

var _ io.Writer = (*diagnosticWriter)(nil)

func (w *diagnosticWriter) Write(data []byte) (int, error) {
	if len(data) != 0 {
		w.reporter.report(w.level)
	}

	return len(data), nil
}

// NewHTTPErrorLogger creates an explicit net/http diagnostic
// logger that borrows the application-owned logging sink.
//
// External messages, panic values and stack traces are not
// passed to the structured logger.
func NewHTTPErrorLogger(logger *slog.Logger) *log.Logger {
	return log.New(
		&diagnosticWriter{
			reporter: newReporter(logger, "net/http"),
			level:    slog.LevelError,
		},
		"",
		0,
	)
}
