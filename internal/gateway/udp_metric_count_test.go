package gateway

import (
	"math"
	"testing"
)

func TestUDPMetricCount(t *testing.T) {
	tests := []struct {
		name  string
		value uint64
		want  int64
	}{
		{
			name:  "zero",
			value: 0,
			want:  0,
		},
		{
			name:  "ordinary_value",
			value: 12345,
			want:  12345,
		},
		{
			name:  "below_signed_limit",
			value: uint64(math.MaxInt64) - 1,
			want:  math.MaxInt64 - 1,
		},
		{
			name:  "signed_limit",
			value: uint64(math.MaxInt64),
			want:  math.MaxInt64,
		},
		{
			name:  "above_signed_limit",
			value: uint64(math.MaxInt64) + 1,
			want:  math.MaxInt64,
		},
		{
			name:  "unsigned_limit",
			value: math.MaxUint64,
			want:  math.MaxInt64,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := udpMetricCount(tt.value); got != tt.want {
				t.Fatalf(
					"udpMetricCount(%d) = %d, want %d",
					tt.value,
					got,
					tt.want,
				)
			}
		})
	}
}
