package evidence

import (
	"errors"
	"strings"
	"testing"
)

func TestVisitRecordsNestingBoundary(t *testing.T) {
	tests := []struct {
		name   string
		arrays int
		want   error
	}{
		{
			name:   "maximum nesting",
			arrays: 127,
		},
		{
			name:   "exceeded nesting",
			arrays: 128,
			want:   ErrInvalidRecord,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := Snapshot{
				complete: []byte(
					"{\"value\":" +
						strings.Repeat("[", test.arrays) +
						"0" +
						strings.Repeat("]", test.arrays) +
						"}\n",
				),
			}

			count := 0

			err := snapshot.VisitRecords(func(_ Record) error {
				count++
				return nil
			})

			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}

			if test.want == nil && count != 1 {
				t.Fatal("maximum nesting record not delivered")
			}

			if test.want != nil && count != 0 {
				t.Fatal("oversized nesting record delivered")
			}
		})
	}
}
