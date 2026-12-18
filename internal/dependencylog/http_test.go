package dependencylog

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPErrorLoggerPrivacy(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(
		slog.NewJSONHandler(&output, nil),
	).With(
		slog.String("runtime.id", "test-runtime"),
	)

	httpLogger := NewHTTPErrorLogger(logger)

	httpLogger.Printf(
		"external failure: %s\n%s",
		"sensitive-network-endpoint",
		"sensitive-stack-trace",
	)

	data := output.String()

	for _, forbidden := range []string{
		"sensitive-network-endpoint",
		"sensitive-stack-trace",
		"external failure",
	} {
		if strings.Contains(data, forbidden) {
			t.Fatalf("external diagnostic content leaked: %q", forbidden)
		}
	}

	if !strings.Contains(data, `"runtime.id":"test-runtime"`) {
		t.Fatal("borrowed logger identity was not preserved")
	}

	records := decodeDiagnosticRecords(t, data)

	if len(records) != 1 {
		t.Fatalf("expected one diagnostic, got %d", len(records))
	}

	record := records[0]

	if record.Message != "dependency.diagnostic" ||
		record.Dependency != "net/http" ||
		record.Level != "ERROR" {
		t.Fatalf("unexpected HTTP diagnostic: %+v", record)
	}
}

func TestHTTPServerPanicDiagnostic(t *testing.T) {
	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))

	server := httptest.NewUnstartedServer(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("sensitive-handler-panic")
		}),
	)

	server.Config.ErrorLog = NewHTTPErrorLogger(logger)

	server.Start()
	defer server.Close()

	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	response, err := server.Client().Do(req)

	if response != nil {
		_ = response.Body.Close()
	}

	if err == nil {
		t.Fatal("expected interrupted HTTP connection")
	}

	server.Close()

	data := output.String()

	if strings.Contains(data, "sensitive-handler-panic") ||
		strings.Contains(data, "goroutine") ||
		strings.Contains(data, "http: panic serving") {
		t.Fatal("raw HTTP panic diagnostic leaked")
	}

	records := decodeDiagnosticRecords(t, data)

	if len(records) == 0 {
		t.Fatal("missing HTTP panic diagnostic")
	}

	for _, record := range records {
		if record.Message != "dependency.diagnostic" ||
			record.Dependency != "net/http" ||
			record.Level != "ERROR" {
			t.Fatalf("unexpected panic diagnostic: %+v", record)
		}
	}
}
