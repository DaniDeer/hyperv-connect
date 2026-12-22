package dependencylog

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"github.com/sirupsen/logrus"
)

func TestLogrusHookSeverity(t *testing.T) {
	tests := []struct {
		level logrus.Level
		want  string
	}{
		{logrus.TraceLevel, "DEBUG"},
		{logrus.DebugLevel, "DEBUG"},
		{logrus.InfoLevel, "INFO"},
		{logrus.WarnLevel, "WARN"},
		{logrus.ErrorLevel, "ERROR"},
		{logrus.FatalLevel, "ERROR"},
		{logrus.PanicLevel, "ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.level.String(), func(t *testing.T) {
			var output bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(
				&output,
				&slog.HandlerOptions{
					Level: slog.LevelDebug,
				},
			))

			hook := &logrusHook{
				reporter: newReporter(logger, "gvisor-tap-vsock"),
			}

			entry := logrus.NewEntry(logrus.New())
			entry.Level = tt.level

			if err := hook.Fire(entry); err != nil {
				t.Fatal(err)
			}

			records := decodeDiagnosticRecords(t, output.String())

			if len(records) != 1 || records[0].Level != tt.want {
				t.Fatalf("unexpected severity mapping: %+v", records)
			}
		})
	}
}

func TestConfiguredLogrusPrivacy(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))
	r := newReporter(logger, "gvisor-tap-vsock")

	upstream := logrus.New()
	upstream.SetLevel(logrus.WarnLevel)

	configureLogrus(upstream, r)

	if upstream.GetLevel() != logrus.WarnLevel {
		t.Fatal("upstream severity threshold changed")
	}

	if upstream.Out != io.Discard {
		t.Fatal("uncontrolled Logrus output remains enabled")
	}

	upstream.WithFields(logrus.Fields{
		"remote": "sensitive-endpoint",
		"packet": "sensitive-packet",
	}).Warn("sensitive-message")

	data := output.String()

	if strings.Contains(data, "sensitive-") {
		t.Fatal("external Logrus content leaked")
	}

	records := decodeDiagnosticRecords(t, data)

	if len(records) != 1 ||
		records[0].Dependency != "gvisor-tap-vsock" ||
		records[0].Level != "WARN" {
		t.Fatalf("unexpected Logrus diagnostic: %+v", records)
	}

	r.stop()

	upstream.Error("post-shutdown-diagnostic")

	if output.String() != data {
		t.Fatal("Logrus emitted diagnostics after reporter stop")
	}
}

func TestDiscardLogrusFormatter(t *testing.T) {
	formatter := discardLogrusFormatter{}

	entry := logrus.NewEntry(logrus.New())
	entry.Message = "sensitive-message"

	data, err := formatter.Format(entry)
	if err != nil {
		t.Fatal(err)
	}

	if len(data) != 0 {
		t.Fatal("Logrus formatter produced uncontrolled output")
	}
}

func TestLogrusHookClassifiesOnlyKnownTransportClosures(t *testing.T) {
	tests := []struct {
		name     string
		message  string
		category string
	}{
		{
			name:     "EOF",
			message:  "cannot receive packets from 10.0.0.1:42, disconnecting: EOF",
			category: "transport_eof",
		},
		{
			name:     "closed connection",
			message:  "cannot receive packets from 10.0.0.1:42, disconnecting: use of closed network connection",
			category: "transport_closed",
		},
		{
			name: "observed Windows host-aborted socket",
			message: "cannot receive packets from vm:service, disconnecting: " +
				"cannot read size from socket: read hvsock " +
				"local-vsock:local-service->remote-vsock:remote-service: " +
				"wsarecv: An established connection was aborted by the software in your host machine.",
			category: "transport_closed",
		},
		{
			name: "unrelated Windows socket failure",
			message: "cannot receive packets from vm:service, disconnecting: " +
				"cannot read size from socket: read hvsock " +
				"local-vsock:local-service->remote-vsock:remote-service: " +
				"wsarecv: An existing connection was forcibly closed by the remote host.",
		},
		{
			name: "same Windows failure from an unexpected syscall",
			message: "cannot receive packets from vm:service, disconnecting: " +
				"cannot read size from socket: read hvsock " +
				"local-vsock:local-service->remote-vsock:remote-service: " +
				"wsasend: An established connection was aborted by the software in your host machine.",
		},
		{
			name:    "unrelated read failure",
			message: "cannot receive packets from 10.0.0.1:42, disconnecting: connection reset by peer",
		},
		{
			name:    "different upstream error path",
			message: "connection failed",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&output, nil))
			hook := &logrusHook{
				reporter: newReporter(logger, "gvisor-tap-vsock"),
			}
			entry := logrus.NewEntry(logrus.New())
			entry.Level = logrus.ErrorLevel
			entry.Message = test.message

			if err := hook.Fire(entry); err != nil {
				t.Fatal(err)
			}

			records := decodeDiagnosticRecords(t, output.String())
			if len(records) != 1 || records[0].Category != test.category {
				t.Fatalf("unexpected classification: %+v", records)
			}
			if strings.Contains(output.String(), "10.0.0.1") ||
				strings.Contains(output.String(), test.message) {
				t.Fatal("raw dependency message or endpoint leaked")
			}
		})
	}
}

func TestLogrusHookClassifiesPinnedGVisorPacketReadErrors(t *testing.T) {
	standardLogger := logrus.StandardLogger()
	previousOutput := standardLogger.Out
	previousFormatter := standardLogger.Formatter
	previousHooks := cloneLogrusHooks(standardLogger.Hooks)
	standardLogger.SetOutput(io.Discard)
	t.Cleanup(func() {
		standardLogger.SetOutput(previousOutput)
		standardLogger.SetFormatter(previousFormatter)
		standardLogger.ReplaceHooks(previousHooks)
	})

	closedSocket := &net.OpError{
		Op:     "read",
		Net:    "hvsock",
		Source: testNetAddr("local-vsock-address"),
		Addr:   testNetAddr("remote-vsock-address"),
		Err:    fmt.Errorf("socket closed: %w", net.ErrClosed),
	}
	if !errors.Is(closedSocket, net.ErrClosed) {
		t.Fatal("test go-winio-shaped closure does not preserve net.ErrClosed")
	}

	tests := []struct {
		name       string
		packetBody bool
		readErr    error
		category   string
	}{
		{"size framing EOF", false, nil, "transport_eof"},
		{"packet framing EOF", true, nil, "transport_eof"},
		{"size framing go-winio closed socket", false, closedSocket, "transport_closed"},
		{
			"observed Windows host-aborted socket",
			false,
			errors.New("read hvsock local-vsock:local-service->remote-vsock:remote-service: " +
				"wsarecv: An established connection was aborted by the software in your host machine."),
			"transport_closed",
		},
		{
			"unrelated Windows socket failure",
			false,
			errors.New("read hvsock local-vsock:local-service->remote-vsock:remote-service: " +
				"wsarecv: An existing connection was forcibly closed by the remote host."),
			"",
		},
		{
			"unexpected syscall for Windows host-aborted text",
			false,
			errors.New("read hvsock local-vsock:local-service->remote-vsock:remote-service: " +
				"wsasend: An established connection was aborted by the software in your host machine."),
			"",
		},
		{"unrelated framed failure", false, errors.New("connection reset by peer"), ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			local, peer := net.Pipe()
			defer func() {
				_ = peer.Close()
			}()

			var conn net.Conn
			switch {
			case test.readErr != nil:
				conn = errorReadConn{Conn: local, err: test.readErr}
			case test.packetBody:
				conn = local
				go func() {
					var header [4]byte
					binary.BigEndian.PutUint32(header[:], 1)
					_, _ = peer.Write(header[:])
					_ = peer.Close()
				}()
			default:
				conn = local
				if err := peer.Close(); err != nil {
					t.Fatal(err)
				}
			}

			var output bytes.Buffer
			reporter := newReporter(
				slog.New(slog.NewJSONHandler(&output, nil)),
				"gvisor-tap-vsock",
			)
			configureLogrus(standardLogger, reporter)

			// Switch.Accept constructs the pinned gvisor framing wrappers and
			// emits its error through the same standard Logrus logger used in
			// production.
			readErr := tap.NewSwitch(false).Accept(
				context.Background(),
				conn,
				types.QemuProtocol,
			)
			reporter.stop()
			if readErr == nil {
				t.Fatal("Switch.Accept unexpectedly accepted a closed packet stream")
			}

			records := decodeDiagnosticRecords(t, output.String())
			if len(records) != 1 || records[0].Category != test.category {
				t.Fatalf("unexpected categorized diagnostic for %q: %+v", test.name, records)
			}
			if strings.Contains(output.String(), "local-vsock-address") ||
				strings.Contains(output.String(), "remote-vsock-address") ||
				strings.Contains(output.String(), readErr.Error()) {
				t.Fatal("raw dependency message or endpoint leaked")
			}
		})
	}
}

func cloneLogrusHooks(hooks logrus.LevelHooks) logrus.LevelHooks {
	clone := make(logrus.LevelHooks, len(hooks))
	for level, levelHooks := range hooks {
		clone[level] = append([]logrus.Hook(nil), levelHooks...)
	}
	return clone
}

type testNetAddr string

func (a testNetAddr) Network() string { return "hvsock" }
func (a testNetAddr) String() string  { return string(a) }

type errorReadConn struct {
	net.Conn
	err error
}

func (c errorReadConn) Read([]byte) (int, error) { return 0, c.err }

func TestLogrusHookClassifiesPinnedHvsockWriteClosure(t *testing.T) {
	closedSocket := &net.OpError{
		Op:     "write",
		Net:    "hvsock",
		Source: testNetAddr("local-vsock:local-service"),
		Addr:   testNetAddr("remote-vsock:remote-service"),
		Err:    fmt.Errorf("socket closed: %w", net.ErrClosed),
	}

	if !errors.Is(closedSocket, net.ErrClosed) {
		t.Fatal("test write closure does not preserve net.ErrClosed")
	}

	tests := []struct {
		name     string
		message  string
		category string
	}{
		{
			name:     "pinned Hyper-V socket write closure",
			message:  closedSocket.Error(),
			category: "transport_closed",
		},
		{
			name:    "unrelated write failure",
			message: "write hvsock local-vsock->remote-vsock: connection reset by peer",
		},
		{
			name:    "different transport",
			message: "write tcp local-vsock->remote-vsock: socket closed: use of closed network connection",
		},
		{
			name:    "unexpected operation",
			message: "read hvsock local-vsock->remote-vsock: socket closed: use of closed network connection",
		},
		{
			name:    "missing address separator",
			message: "write hvsock local-vsock: socket closed: use of closed network connection",
		},
		{
			name:    "missing source address",
			message: "write hvsock ->remote-vsock: socket closed: use of closed network connection",
		},
		{
			name:    "missing destination address",
			message: "write hvsock local-vsock->: socket closed: use of closed network connection",
		},
		{
			name:    "ambiguous addresses",
			message: "write hvsock local-vsock->remote-vsock->other-vsock: socket closed: use of closed network connection",
		},
		{
			name:    "unexpected prefix",
			message: "unrelated: " + closedSocket.Error(),
		},
		{
			name:    "unexpected suffix",
			message: closedSocket.Error() + ": additional failure",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&output, nil))
			hook := &logrusHook{
				reporter: newReporter(logger, "gvisor-tap-vsock"),
			}

			entry := logrus.NewEntry(logrus.New())
			entry.Level = logrus.ErrorLevel
			entry.Message = test.message

			if err := hook.Fire(entry); err != nil {
				t.Fatal(err)
			}

			records := decodeDiagnosticRecords(t, output.String())

			if len(records) != 1 || records[0].Category != test.category {
				t.Fatalf("unexpected classification: %+v", records)
			}

			if strings.Contains(output.String(), test.message) ||
				strings.Contains(output.String(), "local-vsock") ||
				strings.Contains(output.String(), "remote-vsock") {
				t.Fatal("raw dependency message or endpoint leaked")
			}
		})
	}
}
