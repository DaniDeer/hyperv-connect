package dependencylog

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/containers/gvisor-tap-vsock/pkg/tap"
	"github.com/containers/gvisor-tap-vsock/pkg/types"
	"github.com/sirupsen/logrus"
)

func TestLogrusHookClassifiesPinnedWindowsHostAbort(t *testing.T) {
	const wsaConnAborted = syscall.Errno(10053)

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

	if got := wsaConnAborted.Error(); got !=
		"An established connection was aborted by the software in your host machine." {
		t.Fatalf("unexpected pinned WSAECONNABORTED text: %q", got)
	}

	local, peer := net.Pipe()
	t.Cleanup(func() {
		_ = local.Close()
		_ = peer.Close()
	})

	// This follows go-winio v0.6.4 HvsockConn.Read and opErr:
	// WSARecv errno -> os.NewSyscallError("wsarecv", errno) -> net.OpError.
	readErr := &net.OpError{
		Op:     "read",
		Net:    "hvsock",
		Source: testNetAddr("local-vsock:local-service"),
		Addr:   testNetAddr("remote-vsock:remote-service"),
		Err:    os.NewSyscallError("wsarecv", wsaConnAborted),
	}

	var output bytes.Buffer
	reporter := newReporter(
		slog.New(slog.NewJSONHandler(&output, nil)),
		"gvisor-tap-vsock",
	)
	configureLogrus(standardLogger, reporter)
	defer reporter.stop()

	gotErr := tap.NewSwitch(false).Accept(
		context.Background(),
		errorReadConn{Conn: local, err: readErr},
		types.QemuProtocol,
	)
	if gotErr == nil {
		t.Fatal("Switch.Accept unexpectedly accepted an aborted socket")
	}

	records := decodeDiagnosticRecords(t, output.String())
	if len(records) != 1 || records[0].Category != "transport_closed" {
		t.Fatalf("unexpected categorized diagnostic: %+v", records)
	}
	if strings.Contains(output.String(), gotErr.Error()) ||
		strings.Contains(output.String(), "local-vsock") ||
		strings.Contains(output.String(), "remote-vsock") ||
		!errors.Is(readErr, wsaConnAborted) {
		t.Fatal("raw dependency message leaked or native cause was not preserved")
	}
}
