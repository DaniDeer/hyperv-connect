// Package receipt defines native acceptance synchronization messages.
package receipt

import (
	"errors"
	"strconv"
	"strings"
)

const (
	// Version identifies the canonical receipt wire format.
	Version = "HVC1"

	// MaxLineBytes bounds the serialized receipt length.
	MaxLineBytes = 256
)

// Kind identifies a shutdown synchronization message.
type Kind string

const (
	ShutdownAuthorized Kind = "SHUTDOWN-AUTHORIZED"
	ShutdownReady      Kind = "SHUTDOWN-READY"
	HostStopped        Kind = "HOST-STOPPED"
	GuestAccepted      Kind = "GUEST-ACCEPTED"
)

// Counters records completed and validated UDP exchanges.
type Counters struct {
	SentDatagrams     int64
	ReceivedDatagrams int64
	SentBytes         int64
	ReceivedBytes     int64
}

// Receipt represents a typed synchronization message.
type Receipt struct {
	Kind          Kind
	RunID         string
	ConsoleSHA256 string
	Counters      Counters
}

// ErrInvalidReceipt identifies an invalid synchronization receipt.
var ErrInvalidReceipt = errors.New("invalid acceptance receipt")

// Parse decodes a canonical receipt line.
func Parse(line string) (Receipt, error) {
	if len(line) == 0 || len(line) > MaxLineBytes {
		return Receipt{}, ErrInvalidReceipt
	}

	fields := strings.Split(line, " ")
	if len(fields) < 3 || fields[0] != Version {
		return Receipt{}, ErrInvalidReceipt
	}

	result := Receipt{
		Kind:  Kind(fields[1]),
		RunID: fields[2],
	}

	counterStart := 0

	switch result.Kind {
	case ShutdownAuthorized:
		if len(fields) != 3 {
			return Receipt{}, ErrInvalidReceipt
		}
	case ShutdownReady:
		if len(fields) != 7 {
			return Receipt{}, ErrInvalidReceipt
		}
		counterStart = 3
	case HostStopped:
		if len(fields) != 4 {
			return Receipt{}, ErrInvalidReceipt
		}
		result.ConsoleSHA256 = fields[3]
	case GuestAccepted:
		if len(fields) != 8 {
			return Receipt{}, ErrInvalidReceipt
		}
		result.ConsoleSHA256 = fields[3]
		counterStart = 4
	default:
		return Receipt{}, ErrInvalidReceipt
	}

	if counterStart != 0 {
		counters, err := parseCounters(fields[counterStart:])
		if err != nil {
			return Receipt{}, ErrInvalidReceipt
		}
		result.Counters = counters
	}

	encoded, err := Encode(result)
	if err != nil || encoded != line {
		return Receipt{}, ErrInvalidReceipt
	}

	return result, nil
}

// Encode serializes a validated receipt into its canonical line format.
func Encode(receipt Receipt) (string, error) {
	if !validRunID(receipt.RunID) {
		return "", ErrInvalidReceipt
	}

	fields := []string{
		Version,
		string(receipt.Kind),
		receipt.RunID,
	}

	switch receipt.Kind {
	case ShutdownAuthorized:
		if receipt.ConsoleSHA256 != "" ||
			receipt.Counters != (Counters{}) {
			return "", ErrInvalidReceipt
		}
	case ShutdownReady:
		if receipt.ConsoleSHA256 != "" ||
			!validCounters(receipt.Counters) ||
			receipt.Counters.SentDatagrams != 1 {
			return "", ErrInvalidReceipt
		}
		fields = append(fields, formatCounters(receipt.Counters)...)
	case HostStopped:
		if !validLowerHex(receipt.ConsoleSHA256, 64) ||
			receipt.Counters != (Counters{}) {
			return "", ErrInvalidReceipt
		}
		fields = append(fields, receipt.ConsoleSHA256)
	case GuestAccepted:
		if !validLowerHex(receipt.ConsoleSHA256, 64) ||
			!validCounters(receipt.Counters) {
			return "", ErrInvalidReceipt
		}
		fields = append(fields, receipt.ConsoleSHA256)
		fields = append(fields, formatCounters(receipt.Counters)...)
	default:
		return "", ErrInvalidReceipt
	}

	line := strings.Join(fields, " ")
	if len(line) > MaxLineBytes {
		return "", ErrInvalidReceipt
	}

	return line, nil
}

func validRunID(value string) bool {
	return validLowerHex(value, 32) &&
		value != "00000000000000000000000000000000"
}

func validLowerHex(value string, length int) bool {
	if len(value) != length {
		return false
	}

	for index := range len(value) {
		character := value[index]

		if (character < '0' || character > '9') &&
			(character < 'a' || character > 'f') {
			return false
		}
	}

	return true
}

func validCounters(counters Counters) bool {
	return counters.SentDatagrams > 0 &&
		counters.ReceivedDatagrams == counters.SentDatagrams &&
		counters.SentBytes > 0 &&
		counters.ReceivedBytes > 0
}

func parseCounters(fields []string) (Counters, error) {
	if len(fields) != 4 {
		return Counters{}, ErrInvalidReceipt
	}

	var values [4]int64

	for index, field := range fields {
		value, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return Counters{}, ErrInvalidReceipt
		}
		values[index] = value
	}

	return Counters{
		SentDatagrams:     values[0],
		ReceivedDatagrams: values[1],
		SentBytes:         values[2],
		ReceivedBytes:     values[3],
	}, nil
}

func formatCounters(counters Counters) []string {
	return []string{
		strconv.FormatInt(counters.SentDatagrams, 10),
		strconv.FormatInt(counters.ReceivedDatagrams, 10),
		strconv.FormatInt(counters.SentBytes, 10),
		strconv.FormatInt(counters.ReceivedBytes, 10),
	}
}
