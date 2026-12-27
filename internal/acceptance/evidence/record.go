package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

const maxRecordNesting = 128

var (
	ErrInvalidRecord = errors.New(
		"acceptance evidence: invalid JSON record",
	)
	ErrInvalidVisitor = errors.New(
		"acceptance evidence: invalid record visitor",
	)
)

// Record represents a decoded evidence object.
type Record struct {
	fields map[string]any
}

// String returns a field only if its value is a JSON string.
func (r Record) String(name string) (string, bool) {
	value, ok := r.fields[name].(string)

	return value, ok
}

// Uint64 returns an exact unsigned integer field.
func (r Record) Uint64(name string) (uint64, bool) {
	number, ok := r.fields[name].(json.Number)
	if !ok {
		return 0, false
	}

	value, err := strconv.ParseUint(number.String(), 10, 64)
	if err != nil {
		return 0, false
	}

	return value, true
}

// Bool returns a field only if its value is a JSON boolean.
func (r Record) Bool(name string) (bool, bool) {
	value, ok := r.fields[name].(bool)

	return value, ok
}

// Object returns a nested JSON object.
func (r Record) Object(name string) (Record, bool) {
	fields, ok := r.fields[name].(map[string]any)
	if !ok {
		return Record{}, false
	}

	return Record{fields: fields}, true
}

// VisitRecords decodes complete records in their original order.
// A decoding or visitor error terminates the observation.
//
// Visitors must not interpret an incomplete traversal as successful
// evidence qualification.
func (s Snapshot) VisitRecords(visit func(Record) error) error {
	if visit == nil {
		return ErrInvalidVisitor
	}

	remaining := s.complete

	for len(remaining) > 0 {
		line, rest, complete := bytes.Cut(
			remaining,
			[]byte{'\n'},
		)
		if !complete {
			return ErrInvalidRecord
		}

		record, err := decodeRecord(line)
		if err != nil {
			return err
		}

		if err := visit(record); err != nil {
			return err
		}

		remaining = rest
	}

	return nil
}

func decodeRecord(line []byte) (Record, error) {
	if !utf8.Valid(line) {
		return Record{}, ErrInvalidRecord
	}

	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.UseNumber()

	value, err := decodeJSONValue(decoder, 0)
	if err != nil {
		return Record{}, ErrInvalidRecord
	}

	fields, ok := value.(map[string]any)
	if !ok {
		return Record{}, ErrInvalidRecord
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Record{}, ErrInvalidRecord
	}

	return Record{fields: fields}, nil
}

func decodeJSONValue(
	decoder *json.Decoder,
	depth int,
) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, ErrInvalidRecord
	}

	switch value := token.(type) {
	case json.Delim:
		if depth >= maxRecordNesting {
			return nil, ErrInvalidRecord
		}

		switch value {
		case '{':
			return decodeJSONObject(decoder, depth+1)
		case '[':
			return decodeJSONArray(decoder, depth+1)
		default:
			return nil, ErrInvalidRecord
		}

	case nil, bool, string, json.Number:
		return value, nil

	default:
		return nil, ErrInvalidRecord
	}
}

func decodeJSONObject(
	decoder *json.Decoder,
	depth int,
) (map[string]any, error) {
	fields := make(map[string]any)

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, ErrInvalidRecord
		}

		key, ok := token.(string)
		if !ok {
			return nil, ErrInvalidRecord
		}

		if _, exists := fields[key]; exists {
			return nil, ErrInvalidRecord
		}

		value, err := decodeJSONValue(decoder, depth)
		if err != nil {
			return nil, err
		}

		fields[key] = value
	}

	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return nil, ErrInvalidRecord
	}

	return fields, nil
}

func decodeJSONArray(
	decoder *json.Decoder,
	depth int,
) ([]any, error) {
	var values []any

	for decoder.More() {
		value, err := decodeJSONValue(decoder, depth)
		if err != nil {
			return nil, err
		}

		values = append(values, value)
	}

	end, err := decoder.Token()
	if err != nil || end != json.Delim(']') {
		return nil, ErrInvalidRecord
	}

	return values, nil
}
