package operator

// decodeConsoleKey translates one native key event into receipt input.
//
// Key releases and events without character data are ignored.
// Enter is represented by LF. Repeated character events preserve
// their repeat count.
//
// Characters outside ASCII must remain detectably invalid for the
// canonical receipt parser.
func decodeConsoleKey(
	pressed bool,
	repeat uint16,
	character uint16,
) (byte, uint16, bool) {
	if !pressed || repeat == 0 || character == 0 {
		return 0, 0, false
	}

	if character == '\r' {
		return '\n', repeat, true
	}

	if character > 0x7f {
		return 0x80, repeat, true
	}

	return byte(character), repeat, true
}

// consoleKeyBuffer retains repeated characters from a single native
// console event without acquiring another event.
type consoleKeyBuffer struct {
	value     byte
	remaining uint16
}

func (b *consoleKeyBuffer) accept(
	pressed bool,
	repeat uint16,
	character uint16,
) {
	value, remaining, available := decodeConsoleKey(
		pressed,
		repeat,
		character,
	)

	if !available {
		return
	}

	b.value = value
	b.remaining = remaining
}

func (b *consoleKeyBuffer) next() (byte, bool) {
	if b.remaining == 0 {
		return 0, false
	}

	b.remaining--

	return b.value, true
}
