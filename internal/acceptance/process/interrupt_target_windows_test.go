package process

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsInterruptRejectsInvalidTarget(t *testing.T) {
	tests := []struct {
		handle  windows.Handle
		groupID uint32
	}{
		{handle: 0, groupID: 0},
		{handle: 1, groupID: 0},
		{handle: 0, groupID: 1},
	}

	for _, test := range tests {
		err := requestWindowsGroupInterrupt(
			test.handle,
			test.groupID,
		)

		if !errors.Is(err, ErrProcessUnavailable) {
			t.Errorf(
				"interrupt error = %v, want %v",
				err,
				ErrProcessUnavailable,
			)
		}
	}

	if consoleContainsProcess(0) {
		t.Fatal("invalid console process identifier accepted")
	}
}
