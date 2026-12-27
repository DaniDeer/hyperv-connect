package evidence

import (
	"errors"
	"strings"
	"testing"
)

func TestVisitRecordsValid(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte(
			"{\"msg\":\"host.waiting\"}\r\n" +
				"{\"msg\":\"runtime.started\",\"runtime.id\":1}\n" +
				"{\"msg\":\"metrics.snapshot\"," +
				"\"counter\":9007199254740993," +
				"\"maximum\":18446744073709551615," +
				"\"enabled\":true," +
				"\"disabled\":false," +
				"\"metrics\":{\"active\":0,\"requests\":42}," +
				"\"future\":[null,true,{\"name\":\"unknown\"}]}\n",
		),
	}

	count := 0

	err := snapshot.VisitRecords(func(record Record) error {
		count++

		switch count {
		case 1:
			assertStringField(t, record, "msg", "host.waiting")
		case 2:
			assertStringField(t, record, "msg", "runtime.started")
			assertUint64Field(t, record, "runtime.id", 1)
		case 3:
			assertStringField(t, record, "msg", "metrics.snapshot")
			assertUint64Field(t, record, "counter", 9007199254740993)
			assertUint64Field(t, record, "maximum", 18446744073709551615)

			enabled, ok := record.Bool("enabled")
			if !ok || !enabled {
				t.Fatal("true boolean not preserved")
			}

			disabled, ok := record.Bool("disabled")
			if !ok || disabled {
				t.Fatal("false boolean not preserved")
			}

			metrics, ok := record.Object("metrics")
			if !ok {
				t.Fatal("nested object unavailable")
			}

			assertUint64Field(t, metrics, "active", 0)
			assertUint64Field(t, metrics, "requests", 42)
		default:
			t.Fatal("unexpected additional record")
		}

		return nil
	})

	if err != nil {
		t.Fatalf("VisitRecords() failed: %v", err)
	}

	if count != 3 {
		t.Fatalf("visited %d records, want 3", count)
	}
}

func TestVisitRecordsEmpty(t *testing.T) {
	var snapshot Snapshot

	err := snapshot.VisitRecords(func(_ Record) error {
		t.Fatal("empty snapshot produced a record")
		return nil
	})

	if err != nil {
		t.Fatalf("empty snapshot failed: %v", err)
	}
}

func TestVisitRecordsInvalid(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty record", "\n"},
		{"whitespace record", " \t\r\n"},
		{"malformed JSON", "{\"msg\":}\n"},
		{"invalid UTF-8", "{\"msg\":\"\xff\"}\n"},
		{"array", "[]\n"},
		{"string", "\"value\"\n"},
		{"null", "null\n"},
		{"number", "1\n"},
		{"trailing object", "{}{}\n"},
		{"trailing garbage", "{}x\n"},
		{"duplicate key", "{\"msg\":\"a\",\"msg\":\"b\"}\n"},
		{"escaped duplicate key", "{\"msg\":\"a\",\"\\u006dsg\":\"b\"}\n"},
		{"nested duplicate", "{\"x\":{\"a\":1,\"a\":2}}\n"},
		{"array object duplicate", "{\"x\":[{\"a\":1,\"a\":2}]}\n"},
		{"incomplete snapshot invariant", "{}"},
		{
			"excessive nesting",
			"{\"value\":" +
				strings.Repeat("[", 129) +
				"0" +
				strings.Repeat("]", 129) +
				"}\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := Snapshot{
				complete: []byte(test.input),
			}

			err := snapshot.VisitRecords(func(_ Record) error {
				t.Fatal("invalid record delivered to visitor")
				return nil
			})

			if !errors.Is(err, ErrInvalidRecord) {
				t.Errorf(
					"error = %v, want %v",
					err,
					ErrInvalidRecord,
				)
			}
		})
	}
}

func TestVisitRecordsTypedFields(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte(
			"{\"text\":\"123\",\"negative\":-1," +
				"\"fraction\":1.5,\"exponent\":1e3," +
				"\"overflow\":18446744073709551616," +
				"\"zero\":0,\"truth\":true,\"nothing\":null," +
				"\"array\":[1],\"object\":{},\"number\":7}\n",
		),
	}

	err := snapshot.VisitRecords(func(record Record) error {
		assertStringField(t, record, "text", "123")
		assertUint64Field(t, record, "zero", 0)
		assertUint64Field(t, record, "number", 7)

		for _, field := range []string{
			"text", "negative", "fraction", "exponent",
			"overflow", "truth", "nothing", "array",
			"object", "missing",
		} {
			if _, ok := record.Uint64(field); ok {
				t.Errorf("invalid unsigned integer accepted: %s", field)
			}
		}

		if _, ok := record.String("number"); ok {
			t.Fatal("number converted implicitly to string")
		}

		if _, ok := record.Bool("number"); ok {
			t.Fatal("number converted implicitly to boolean")
		}

		if _, ok := record.Object("array"); ok {
			t.Fatal("array converted implicitly to object")
		}

		if _, ok := record.Object("object"); !ok {
			t.Fatal("empty JSON object rejected")
		}

		return nil
	})

	if err != nil {
		t.Fatalf("VisitRecords() failed: %v", err)
	}
}

func TestVisitRecordsVisitorFailure(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte("{}\n{}\n"),
	}

	synthetic := errors.New("synthetic visitor failure")
	count := 0

	err := snapshot.VisitRecords(func(_ Record) error {
		count++
		return synthetic
	})

	if !errors.Is(err, synthetic) {
		t.Errorf("error = %v, want %v", err, synthetic)
	}

	if count != 1 {
		t.Errorf("visited %d records after failure, want 1", count)
	}
}

func TestVisitRecordsInvalidVisitor(t *testing.T) {
	var snapshot Snapshot

	if err := snapshot.VisitRecords(nil); !errors.Is(
		err,
		ErrInvalidVisitor,
	) {
		t.Errorf("error = %v, want %v", err, ErrInvalidVisitor)
	}
}

func TestVisitRecordsLaterInvalidRecord(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte("{}\ninvalid\n{}\n"),
	}

	count := 0

	err := snapshot.VisitRecords(func(_ Record) error {
		count++
		return nil
	})

	if !errors.Is(err, ErrInvalidRecord) {
		t.Errorf("error = %v, want %v", err, ErrInvalidRecord)
	}

	if count != 1 {
		t.Errorf("visited %d valid records, want 1", count)
	}
}

func assertStringField(
	t *testing.T,
	record Record,
	name string,
	want string,
) {
	t.Helper()

	actual, ok := record.String(name)
	if !ok || actual != want {
		t.Fatalf("field %s = %q, want %q", name, actual, want)
	}
}

func assertUint64Field(
	t *testing.T,
	record Record,
	name string,
	want uint64,
) {
	t.Helper()

	actual, ok := record.Uint64(name)
	if !ok || actual != want {
		t.Fatalf("field %s = %d, want %d", name, actual, want)
	}
}
