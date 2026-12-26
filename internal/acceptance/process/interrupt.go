package process

import "errors"

// ErrInterruptFailed indicates that a cooperative process interrupt
// could not be requested.
var ErrInterruptFailed = errors.New(
	"acceptance process: interrupt failed",
)

// RequestInterrupt requests cooperative shutdown of the owned process.
//
// An interrupt request does not establish successful process termination.
// The caller must independently observe the process exit.
func (p *Process) RequestInterrupt() error {
	if p == nil || p.process == nil || p.done == nil {
		return ErrProcessUnavailable
	}

	select {
	case <-p.done:
		return ErrProcessUnavailable
	default:
	}

	return requestProcessInterrupt(p.process)
}
