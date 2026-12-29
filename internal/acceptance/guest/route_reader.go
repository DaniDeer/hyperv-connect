package guest

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
)

// guestProcRouteOpen returns an acquired read-only resource.
//
// An unavailable resource must be represented by a nil
// interface, not a typed nil resource.
type guestProcRouteOpen func() (io.ReadCloser, error)

// guestProcRouteReader verifies cancellation and reader
// progress around each synchronous read operation.
//
// It does not acquire or release the underlying resource
// and does not start background operations.
type guestProcRouteReader struct {
	ctx    context.Context
	source io.Reader
}

func (reader guestProcRouteReader) Read(
	target []byte,
) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}

	n, err := reader.source.Read(target)

	if n < 0 || n > len(target) {
		return 0, errors.Join(
			errGuestRouteObservationUnavailable,
			err,
			reader.ctx.Err(),
		)
	}

	if status := reader.ctx.Err(); status != nil {
		return n, errors.Join(status, err)
	}

	if n == 0 && err == nil {
		return 0, io.ErrNoProgress
	}

	return n, err
}

// readGuestProcRoutesWith acquires and releases an exclusively
// owned read-only routing observation resource.
//
// Input consumption is bounded by the qualified parser limit
// plus one byte for oversized input detection.
//
// No observation may be published after a read, parsing,
// cancellation, or resource release failure.
func readGuestProcRoutesWith(
	ctx context.Context,
	open guestProcRouteOpen,
	order binary.ByteOrder,
) (observed []guestRouteObservation, result error) {
	if ctx == nil ||
		open == nil ||
		!validGuestProcRouteByteOrder(order) {
		return nil, errGuestRouteObservationUnavailable
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	resource, err := open()

	if resource != nil {
		defer func() {
			cleanup := errors.Join(
				resource.Close(),
				ctx.Err(),
			)

			if cleanup != nil {
				observed = nil

				result = errors.Join(
					errGuestRouteObservationUnavailable,
					result,
					cleanup,
				)
			}
		}()
	}

	if err != nil || resource == nil {
		return nil, errors.Join(
			errGuestRouteObservationUnavailable,
			err,
			ctx.Err(),
		)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	reader := guestProcRouteReader{
		ctx:    ctx,
		source: resource,
	}

	data, err := io.ReadAll(
		io.LimitReader(
			reader,
			guestProcRouteMaxBytes+1,
		),
	)
	if err != nil {
		return nil, errors.Join(
			errGuestRouteObservationUnavailable,
			err,
		)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return parseGuestProcRoutes(data, order)
}
