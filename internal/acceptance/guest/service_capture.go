package guest

import (
	"bytes"
	"errors"
	"io"
)

var errGuestServiceOutputTooLarge = errors.New(
	"guest service state output exceeds permitted size",
)

// guestServiceStateCapture owns a bounded copy of service
// state output.
//
// A single process output stream may write to the capture.
// The caller may inspect its snapshot after independent
// process exit observation has completed.
//
// Output beyond the size limit invalidates the entire
// observation. Subsequent output is consumed and discarded.
type guestServiceStateCapture struct {
	data     [guestServiceStateMaxBytes]byte
	size     int
	overflow bool
}

var _ io.Writer = (*guestServiceStateCapture)(nil)

// Write consumes process output without allowing unbounded
// memory growth.
//
// A size violation is recorded separately from the writer
// result so the process output stream can continue draining.
func (capture *guestServiceStateCapture) Write(
	data []byte,
) (int, error) {
	if capture == nil {
		return 0, errGuestServiceStateUnavailable
	}

	if capture.overflow {
		return len(data), nil
	}

	if len(data) > len(capture.data)-capture.size {
		clear(capture.data[:])

		capture.size = 0
		capture.overflow = true

		return len(data), nil
	}

	capture.size += copy(
		capture.data[capture.size:],
		data,
	)

	return len(data), nil
}

// snapshot returns independently owned captured output.
//
// A size violation invalidates the entire observation.
func (capture *guestServiceStateCapture) snapshot() ([]byte, error) {
	if capture == nil {
		return nil, errGuestServiceStateUnavailable
	}

	if capture.overflow {
		return nil, errGuestServiceOutputTooLarge
	}

	if capture.size == 0 {
		return nil, nil
	}

	return bytes.Clone(capture.data[:capture.size]), nil
}
