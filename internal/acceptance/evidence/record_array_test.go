package evidence

import "testing"

func TestRecordObjectsValid(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte(`{"snapshot":{"metrics":[{"name":"hyperv_connect.flow.active","attributes":{"protocol":"tcp"},"value":18446744073709551615},{"name":"hyperv_connect.flow.requests","attributes":{"protocol":"udp"},"value":3}]}}` + "\n"),
	}

	err := snapshot.VisitRecords(func(record Record) error {
		nested, ok := record.Object("snapshot")
		if !ok {
			t.Fatal("snapshot object unavailable")
		}

		metrics, ok := nested.Objects("metrics")
		if !ok {
			t.Fatal("valid metrics object array rejected")
		}

		if len(metrics) != 2 {
			t.Fatalf("metric count = %d, want 2", len(metrics))
		}

		expected := []struct {
			name     string
			protocol string
			value    uint64
		}{
			{
				name:     "hyperv_connect.flow.active",
				protocol: "tcp",
				value:    ^uint64(0),
			},
			{
				name:     "hyperv_connect.flow.requests",
				protocol: "udp",
				value:    3,
			},
		}

		for i, want := range expected {
			name, ok := metrics[i].String("name")
			if !ok || name != want.name {
				t.Errorf("metric %d name = %q, want %q", i, name, want.name)
			}

			attributes, ok := metrics[i].Object("attributes")
			if !ok {
				t.Fatalf("metric %d attributes unavailable", i)
			}

			protocol, ok := attributes.String("protocol")
			if !ok || protocol != want.protocol {
				t.Errorf("metric %d protocol = %q, want %q", i, protocol, want.protocol)
			}

			value, ok := metrics[i].Uint64("value")
			if !ok || value != want.value {
				t.Errorf("metric %d value = %d, want %d", i, value, want.value)
			}
		}

		return nil
	})

	if err != nil {
		t.Fatalf("VisitRecords() failed: %v", err)
	}
}

func TestRecordObjectsEmpty(t *testing.T) {
	snapshot := Snapshot{
		complete: []byte("{\"metrics\":[]}\n"),
	}

	err := snapshot.VisitRecords(func(record Record) error {
		metrics, ok := record.Objects("metrics")

		if !ok {
			t.Fatal("empty object array rejected")
		}

		if len(metrics) != 0 {
			t.Fatalf("metric count = %d, want 0", len(metrics))
		}

		return nil
	})

	if err != nil {
		t.Fatalf("VisitRecords() failed: %v", err)
	}
}

func TestRecordObjectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"missing", `{}`},
		{"null", `{"metrics":null}`},
		{"object", `{"metrics":{}}`},
		{"string", `{"metrics":"invalid"}`},
		{"number", `{"metrics":1}`},
		{"boolean", `{"metrics":true}`},
		{"null element", `{"metrics":[null]}`},
		{"string element", `{"metrics":["invalid"]}`},
		{"number element", `{"metrics":[1]}`},
		{"boolean element", `{"metrics":[false]}`},
		{"nested array", `{"metrics":[[]]}`},
		{"mixed array", `{"metrics":[{},1,{}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := Snapshot{
				complete: []byte(tt.data + "\n"),
			}

			err := snapshot.VisitRecords(func(record Record) error {
				metrics, ok := record.Objects("metrics")

				if ok || metrics != nil {
					t.Fatal("invalid array accepted or partial result returned")
				}

				return nil
			})

			if err != nil {
				t.Fatalf("VisitRecords() failed: %v", err)
			}
		})
	}
}

func TestRecordObjectsZeroValue(t *testing.T) {
	var record Record

	metrics, ok := record.Objects("metrics")

	if ok || metrics != nil {
		t.Fatal("zero-valued record returned an object array")
	}
}
