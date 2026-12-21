package dependencylog

import (
	"io"
	"log/slog"
	"strings"

	"github.com/sirupsen/logrus"
)

// logrusHook forwards only the severity of a Logrus event.
// External messages, fields and contexts remain untrusted.
type logrusHook struct {
	reporter *reporter
}

var _ logrus.Hook = (*logrusHook)(nil)

func (h *logrusHook) Levels() []logrus.Level {
	return []logrus.Level{
		logrus.TraceLevel,
		logrus.DebugLevel,
		logrus.InfoLevel,
		logrus.WarnLevel,
		logrus.ErrorLevel,
		logrus.FatalLevel,
		logrus.PanicLevel,
	}
}

func (h *logrusHook) Fire(entry *logrus.Entry) error {
	if entry == nil {
		return nil
	}

	switch entry.Level {
	case logrus.TraceLevel, logrus.DebugLevel:
		h.reporter.report(slog.LevelDebug)

	case logrus.InfoLevel:
		h.reporter.report(slog.LevelInfo)

	case logrus.WarnLevel:
		h.reporter.report(slog.LevelWarn)

	case logrus.ErrorLevel, logrus.FatalLevel, logrus.PanicLevel:
		if category := transportTerminationCategory(entry.Message); category != "" {
			h.reporter.reportCategory(slog.LevelError, category)
		} else {
			h.reporter.report(slog.LevelError)
		}
	}

	return nil
}

// transportTerminationCategory recognizes only the pinned gvisor tap
// Switch.Accept packet-read errors that wrap io.EOF or net.ErrClosed.
// The message is inspected in memory and is never retained or emitted.
func transportTerminationCategory(message string) string {
	const prefix = "cannot receive packets from "

	if !strings.HasPrefix(message, prefix) {
		return ""
	}

	remainder := strings.TrimPrefix(message, prefix)
	separator := ", disconnecting: "
	index := strings.LastIndex(remainder, separator)
	if index <= 0 {
		return ""
	}

	switch remainder[index+len(separator):] {
	case "EOF":
		return "transport_eof"
	case "use of closed network connection":
		return "transport_closed"
	default:
		return ""
	}
}

// discardLogrusFormatter prevents serialization of external
// messages and attributes for the original output path.
type discardLogrusFormatter struct{}

var _ logrus.Formatter = discardLogrusFormatter{}

func (discardLogrusFormatter) Format(*logrus.Entry) ([]byte, error) {
	return nil, nil
}

// configureLogrus installs one controlled diagnostic hook.
//
// The caller must configure the logger before starting its
// producers. The existing Logrus severity threshold is preserved.
func configureLogrus(
	logger *logrus.Logger,
	r *reporter,
) {
	logger.SetOutput(io.Discard)
	logger.SetFormatter(discardLogrusFormatter{})

	logger.ReplaceHooks(make(logrus.LevelHooks))
	logger.AddHook(&logrusHook{
		reporter: r,
	})
}
