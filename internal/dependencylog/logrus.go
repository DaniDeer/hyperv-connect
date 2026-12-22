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
// packet-read and Hyper-V socket write termination errors.
// The message is inspected in memory and is never retained or emitted.
func transportTerminationCategory(message string) string {
	if isGoWinIOWriteClosedError(message) {
		return "transport_closed"
	}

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

	packetError := remainder[index+len(separator):]
	var cause string
	switch {
	case strings.HasPrefix(packetError, "cannot read size from socket: "):
		cause = strings.TrimPrefix(packetError, "cannot read size from socket: ")
	case strings.HasPrefix(packetError, "cannot read packet from socket: "):
		cause = strings.TrimPrefix(packetError, "cannot read packet from socket: ")
	default:
		cause = packetError
	}

	if cause != packetError {
		if cause == "EOF" {
			return "transport_eof"
		}
		if cause == "use of closed network connection" ||
			isGoWinIOTransportClosedError(cause) {
			return "transport_closed"
		}
		return ""
	}

	// Retain the original direct forms for supported transports that return
	// the terminal cause without gvisor's packet framing context.
	switch packetError {
	case "EOF":
		return "transport_eof"
	case "use of closed network connection":
		return "transport_closed"
	default:
		return ""
	}
}

// isGoWinIOWriteClosedError recognizes the pinned go-winio closed-socket
// write error emitted directly by gvisor tap's packet transmission path.
// Other write errors remain unclassified.
func isGoWinIOWriteClosedError(message string) bool {
	const prefix = "write hvsock "
	const suffix = ": socket closed: use of closed network connection"

	addresses, ok := strings.CutPrefix(message, prefix)
	if !ok {
		return false
	}

	addresses, ok = strings.CutSuffix(addresses, suffix)
	if !ok {
		return false
	}

	local, remote, ok := strings.Cut(addresses, "->")
	return ok && local != "" && remote != "" &&
		!strings.Contains(remote, "->")
}

// isGoWinIOTransportClosedError recognizes terminal errors from the pinned
// go-winio HvsockConn.Read path. Besides ErrSocketClosed wrapping net.ErrClosed,
// Windows can return WSAECONNABORTED from WSARecv when the host closes the
// connection. Both are wrapped in a read-hvsock net.OpError. Endpoint strings
// are checked structurally but are never emitted or retained.
func isGoWinIOTransportClosedError(message string) bool {
	const prefix = "read hvsock "

	var suffix string
	switch {
	case strings.HasSuffix(
		message,
		": socket closed: use of closed network connection",
	):
		suffix = ": socket closed: use of closed network connection"
	case strings.HasSuffix(
		message,
		": wsarecv: An established connection was aborted by the software in your host machine.",
	):
		suffix = ": wsarecv: An established connection was aborted by the software in your host machine."
	default:
		return false
	}

	if !strings.HasPrefix(message, prefix) || !strings.HasSuffix(message, suffix) {
		return false
	}

	addresses := strings.TrimSuffix(strings.TrimPrefix(message, prefix), suffix)
	separator := strings.Index(addresses, "->")
	return separator > 0 &&
		separator+2 < len(addresses) &&
		!strings.Contains(addresses[separator+2:], "->")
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
