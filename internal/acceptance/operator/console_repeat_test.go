package operator

import "testing"

func TestConsoleKeyBufferRepeatedInput(t *testing.T) {
	var buffer consoleKeyBuffer

	if _, available := buffer.next(); available {
		t.Fatal("empty console buffer returned input")
	}

	buffer.accept(true, 3, 'H')

	for index := range 3 {
		value, available := buffer.next()

		if !available || value != 'H' {
			t.Fatalf(
				"repeated character %d = %d, %t",
				index,
				value,
				available,
			)
		}
	}

	if _, available := buffer.next(); available {
		t.Fatal("repeated input exceeded native repeat count")
	}

	buffer.accept(true, 1, '\r')

	if value, available := buffer.next(); !available || value != '\n' {
		t.Fatal("console Enter was not translated")
	}

	buffer.accept(false, 1, 'H')

	if _, available := buffer.next(); available {
		t.Fatal("key release returned input")
	}
}

func TestConsoleKeyBufferMaximumRepeat(t *testing.T) {
	var buffer consoleKeyBuffer

	buffer.accept(true, 65535, 'a')

	for index := range 65535 {
		value, available := buffer.next()

		if !available || value != 'a' {
			t.Fatalf("repeated character lost at %d", index)
		}
	}

	if _, available := buffer.next(); available {
		t.Fatal("unexpected input after maximum repeat count")
	}
}
