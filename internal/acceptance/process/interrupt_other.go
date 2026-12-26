//go:build !windows

package process

import (
	"errors"
	"os"
	"os/exec"
)

func configureProcess(_ *exec.Cmd) {
}

func requestProcessInterrupt(owned *os.Process) error {
	if err := owned.Signal(os.Interrupt); err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return ErrProcessUnavailable
		}

		return ErrInterruptFailed
	}

	return nil
}
