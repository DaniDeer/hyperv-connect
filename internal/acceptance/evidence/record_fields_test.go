package evidence

import "testing"

func TestRecordFieldCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		record Record
		want   int
	}{
		{
			name: "zero value",
		},
		{
			name:   "empty object",
			record: Record{fields: map[string]any{}},
		},
		{
			name: "single field",
			record: Record{fields: map[string]any{
				"protocol": "tcp",
			}},
			want: 1,
		},
		{
			name: "multiple fields including null",
			record: Record{fields: map[string]any{
				"protocol": "udp",
				"reason":   "policy",
				"optional": nil,
			}},
			want: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.record.FieldCount(); got != tt.want {
				t.Fatalf("FieldCount() = %d, want %d", got, tt.want)
			}
		})
	}
}
