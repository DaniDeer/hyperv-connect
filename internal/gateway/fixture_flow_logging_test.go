package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
)

type flowLogSink struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (s *flowLogSink) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buffer.Write(data)
}

func (s *flowLogSink) snapshot() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	return bytes.Clone(s.buffer.Bytes())
}

// newFlowLoggingFixture captures actual forwarder audit events.
// Assertions run after the test has released its runtime workers.
func newFlowLoggingFixture(
	t *testing.T,
	protocol string,
	mode string,
) *slog.Logger {
	t.Helper()

	sink := &flowLogSink{}

	t.Cleanup(func() {
		if t.Failed() {
			return
		}

		assertFlowLogging(
			t,
			sink.snapshot(),
			protocol,
			mode,
		)
	})

	return slog.New(slog.NewJSONHandler(sink, nil))
}

type flowLogRecord struct {
	Message           string `json:"msg"`
	Component         string `json:"component"`
	Protocol          string `json:"protocol"`
	Mode              string `json:"mode"`
	Outcome           string `json:"outcome"`
	Reason            string `json:"reason"`
	SentBytes         *int64 `json:"sent_bytes"`
	ReceivedBytes     *int64 `json:"received_bytes"`
	SentDatagrams     *int64 `json:"sent_datagrams"`
	ReceivedDatagrams *int64 `json:"received_datagrams"`
	DiscardedBytes    *int64 `json:"discarded_bytes"`
}

func assertFlowLogging(
	t *testing.T,
	data []byte,
	protocol string,
	mode string,
) {
	t.Helper()

	decoder := json.NewDecoder(bytes.NewReader(data))

	closed := 0
	rejected := 0

	for {
		var record flowLogRecord

		err := decoder.Decode(&record)

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatalf("decode flow log: %v", err)
		}

		if record.Message != "flow.closed" &&
			record.Message != "flow.rejected" {
			continue
		}

		if record.Component != "forwarder" {
			t.Errorf("unexpected flow component: %q", record.Component)
		}

		if record.Protocol != protocol {
			t.Errorf("unexpected flow protocol: %q", record.Protocol)
		}

		switch record.Message {
		case "flow.closed":
			closed++

			assertClosedFlowLog(t, record, protocol, mode)

		case "flow.rejected":
			rejected++

			if record.Reason != "policy" {
				t.Errorf("unexpected rejection reason: %q", record.Reason)
			}
		}
	}

	if closed != 1 {
		t.Errorf("closed flow events: got %d, want 1", closed)
	}

	if rejected == 0 {
		t.Error("missing policy rejection event")
	}
}

func assertClosedFlowLog(
	t *testing.T,
	record flowLogRecord,
	protocol string,
	mode string,
) {
	t.Helper()

	if record.Mode != mode {
		t.Errorf("flow mode: got %q, want %q", record.Mode, mode)
	}

	switch record.Outcome {
	case "success", "cancelled", "idle_timeout":
	default:
		t.Errorf("unexpected flow outcome: %q", record.Outcome)
	}

	if record.SentBytes == nil || record.ReceivedBytes == nil {
		t.Error("missing flow byte counters")
	}

	if record.SentBytes != nil && *record.SentBytes < 0 {
		t.Error("negative sent byte counter")
	}

	if record.ReceivedBytes != nil && *record.ReceivedBytes < 0 {
		t.Error("negative received byte counter")
	}

	switch protocol {
	case "tcp":
		if record.SentDatagrams != nil ||
			record.ReceivedDatagrams != nil {
			t.Error("TCP event contains UDP datagram counters")
		}

	case "udp":
		if record.SentDatagrams == nil ||
			record.ReceivedDatagrams == nil {
			t.Error("UDP event is missing datagram counters")
		} else if *record.SentDatagrams <= 0 ||
			*record.ReceivedDatagrams <= 0 {
			t.Error("UDP event contains invalid datagram counters")
		}
	}

	if mode == "local echo test" {
		if record.DiscardedBytes == nil {
			t.Error("local echo event is missing discarded byte counter")
		}
	} else if record.DiscardedBytes != nil {
		t.Error("unexpected discarded byte counter")
	}
}
