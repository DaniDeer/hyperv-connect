package dependencylog

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"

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
