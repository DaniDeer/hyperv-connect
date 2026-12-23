package host

import "testing"

func TestHypervisorPresentFromECX(t *testing.T) {
	tests := []struct {
		name string
		ecx  uint32
		want bool
	}{
		{
			name: "zero_features",
			ecx:  0x00000000,
		},
		{
			name: "hypervisor_bit_only",
			ecx:  0x80000000,
			want: true,
		},
		{
			name: "lower_features_only",
			ecx:  0x7fffffff,
		},
		{
			name: "adjacent_feature_bit",
			ecx:  0x40000000,
		},
		{
			name: "hypervisor_and_other_features",
			ecx:  0xc0000001,
			want: true,
		},
		{
			name: "all_features",
			ecx:  0xffffffff,
			want: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := hypervisorPresentFromECX(test.ecx)

			if got != test.want {
				t.Errorf(
					"hypervisorPresentFromECX(%#08x) = %t, want %t",
					test.ecx,
					got,
					test.want,
				)
			}
		})
	}
}
