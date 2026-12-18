package dependencylog

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	gvisorlog "gvisor.dev/gvisor/pkg/log"
)

func TestGVisorEmitter(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(
		&output,
		&slog.HandlerOptions{
			Level: slog.LevelDebug,
		},
	))

	r := newReporter(logger, "gvisor")

	emitter := &gvisorEmitter{
		reporter: r,
	}

	tests := []struct {
		level gvisorlog.Level
		want  string
	}{
		{gvisorlog.Debug, "DEBUG"},
		{gvisorlog.Info, "INFO"},
		{gvisorlog.Warning, "WARN"},
	}

	for _, tt := range tests {
		emitter.Emit(
			0,
			tt.level,
			time.Now(),
			"sensitive-network-message: %s",
			"sensitive-network-address",
		)
	}

	data := output.String()

	if strings.Contains(data, "sensitive-") {
		t.Fatal("external gVisor diagnostic content leaked")
	}

	records := decodeDiagnosticRecords(t, data)

	if len(records) != len(tests) {
		t.Fatalf("unexpected diagnostic count: %d", len(records))
	}

	for i, record := range records {
		if record.Message != "dependency.diagnostic" ||
			record.Dependency != "gvisor" ||
			record.Level != tests[i].want {
			t.Fatalf("unexpected gVisor diagnostic: %+v", record)
		}
	}

	r.stop()

	emitter.Emit(
		0,
		gvisorlog.Warning,
		time.Now(),
		"post-shutdown-diagnostic",
	)

	if output.String() != data {
		t.Fatal("gVisor emitted diagnostics after reporter stop")
	}
}
