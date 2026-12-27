package operator

import "testing"

func TestDecodeConsoleKeyValid(t *testing.T) {
	cases := []struct {
		name      string
		character uint16
		repeat    uint16
		want      byte
	}{
		{"ascii", 'H', 1, 'H'},
		{"space", ' ', 1, ' '},
		{"enter", '\r', 1, '\n'},
		{"newline", '\n', 1, '\n'},
		{"repeated_digit", '7', 5, '7'},
		{"repeat_upper_boundary", 'a', 65535, 'a'},
		{"backspace", 8, 1, 8},
		{"escape", 27, 1, 27},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value, repeat, available := decodeConsoleKey(
				true,
				tc.repeat,
				tc.character,
			)

			if !available ||
				value != tc.want ||
				repeat != tc.repeat {
				t.Fatalf(
					"decoded key = %d, %d, %t",
					value,
					repeat,
					available,
				)
			}
		})
	}
}

func TestDecodeConsoleKeyIgnored(t *testing.T) {
	cases := []struct {
		pressed   bool
		repeat    uint16
		character uint16
	}{
		{false, 1, 'H'},
		{true, 1, 0},
		{true, 0, 'H'},
		{false, 0, 0},
	}

	for index, tc := range cases {
		value, repeat, available := decodeConsoleKey(
			tc.pressed,
			tc.repeat,
			tc.character,
		)

		if available || value != 0 || repeat != 0 {
			t.Fatalf(
				"ignored key %d = %d, %d, %t",
				index,
				value,
				repeat,
				available,
			)
		}
	}
}

func TestDecodeConsoleKeyNonASCII(t *testing.T) {
	for _, character := range []uint16{
		0x0080,
		0x00e4,
		0x0148,
		0xd800,
		0xdc00,
		0xffff,
	} {
		value, repeat, available := decodeConsoleKey(
			true,
			1,
			character,
		)

		if !available || repeat != 1 || value < 0x80 {
			t.Fatalf(
				"non-ASCII key %04x = %d, %d, %t",
				character,
				value,
				repeat,
				available,
			)
		}
	}
}
