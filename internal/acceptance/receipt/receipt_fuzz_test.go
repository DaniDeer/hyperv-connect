package receipt

import (
	"errors"
	"strings"
	"testing"
)

func FuzzParseReceipt(f *testing.F) {
	for _, test := range validReceipts() {
		f.Add(test.line)
	}

	f.Add("")
	f.Add("HVC1")
	f.Add("HVC1 UNKNOWN")
	f.Add("\x00")
	f.Add(strings.Repeat("x", MaxLineBytes+1))
	f.Add("HVC1 SHUTDOWN-READY " + testRunID + " +1 1 33 123")
	f.Add("HVC1 SHUTDOWN-READY " + testRunID + " 1 1 9223372036854775808 123")

	f.Fuzz(func(t *testing.T, line string) {
		parsed, err := Parse(line)

		if err != nil {
			if !errors.Is(err, ErrInvalidReceipt) {
				t.Fatal("unexpected receipt parsing error")
			}

			if parsed != (Receipt{}) {
				t.Fatal("rejected input returned a partial receipt")
			}

			return
		}

		if len(line) > MaxLineBytes {
			t.Fatal("oversized input was accepted")
		}

		for index := range len(line) {
			if line[index] < 0x20 || line[index] > 0x7e {
				t.Fatal("nonprintable or non-ASCII input was accepted")
			}
		}

		encoded, err := Encode(parsed)
		if err != nil {
			t.Fatal("parsed receipt could not be encoded")
		}

		if encoded != line {
			t.Fatal("parser accepted a noncanonical receipt")
		}
	})
}

func FuzzEncodeReceipt(f *testing.F) {
	for _, test := range validReceipts() {
		receipt := test.want

		f.Add(
			string(receipt.Kind),
			receipt.RunID,
			receipt.ConsoleSHA256,
			receipt.Counters.SentDatagrams,
			receipt.Counters.ReceivedDatagrams,
			receipt.Counters.SentBytes,
			receipt.Counters.ReceivedBytes,
		)
	}

	f.Add("", "", "", int64(0), int64(0), int64(0), int64(0))

	const maximum = int64(1<<63 - 1)

	f.Add(
		string(GuestAccepted),
		testRunID,
		testHash,
		maximum,
		maximum,
		maximum,
		maximum,
	)

	f.Fuzz(func(
		t *testing.T,
		kind string,
		runID string,
		consoleHash string,
		sentDatagrams int64,
		receivedDatagrams int64,
		sentBytes int64,
		receivedBytes int64,
	) {
		original := Receipt{
			Kind:          Kind(kind),
			RunID:         runID,
			ConsoleSHA256: consoleHash,
			Counters: Counters{
				SentDatagrams:     sentDatagrams,
				ReceivedDatagrams: receivedDatagrams,
				SentBytes:         sentBytes,
				ReceivedBytes:     receivedBytes,
			},
		}

		encoded, err := Encode(original)

		if err != nil {
			if !errors.Is(err, ErrInvalidReceipt) {
				t.Fatal("unexpected receipt encoding error")
			}

			if encoded != "" {
				t.Fatal("invalid receipt produced serialized output")
			}

			return
		}

		if len(encoded) > MaxLineBytes {
			t.Fatal("encoder produced oversized output")
		}

		parsed, err := Parse(encoded)
		if err != nil {
			t.Fatal("encoded receipt could not be parsed")
		}

		if parsed != original {
			t.Fatal("round-trip changed the typed receipt")
		}
	})
}
