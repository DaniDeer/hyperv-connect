package evidence

import "testing"

func TestRecordHas(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte(`{"null":null,"zero":0,"empty":"","false":false,"object":{},"array":[]}` + "\n"),
	}

	err := snapshot.VisitRecords(func(record Record) error {
		for _, name := range []string{
			"null",
			"zero",
			"empty",
			"false",
			"object",
			"array",
		} {
			if !record.Has(name) {
				t.Errorf("present field %q not recognized", name)
			}
		}

		for _, name := range []string{
			"missing",
			"Null",
			"",
		} {
			if record.Has(name) {
				t.Errorf("absent field %q reported present", name)
			}
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestRecordHasZeroValue(t *testing.T) {
	var record Record

	if record.Has("anything") {
		t.Fatal("zero-valued record contains a field")
	}
}
