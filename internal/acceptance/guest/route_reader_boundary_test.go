package guest

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"testing/iotest"
	"time"
)

type guestRouteReaderTestReadFunc func([]byte) (int, error)

func (read guestRouteReaderTestReadFunc) Read(
	target []byte,
) (int, error) {
	return read(target)
}

func TestGuestNativeRouteReadInvalidReadCount(t *testing.T) {
	cases := []struct {
		name  string
		count func([]byte) int
	}{
		{
			name: "negative count",
			count: func(_ []byte) int {
				return -1
			},
		},
		{
			name: "excessive count",
			count: func(target []byte) int {
				return len(target) + 1
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newGuestRouteReaderTestFixture()

			f.resource.source = guestRouteReaderTestReadFunc(
				func(target []byte) (int, error) {
					return tc.count(target), nil
				},
			)

			observed, err := f.observe(t.Context())

			assertGuestRouteReaderFailure(
				t,
				observed,
				err,
				errGuestRouteObservationUnavailable,
			)

			if f.resource.readCalls != 1 ||
				f.resource.closeCalls != 1 {
				t.Fatal("invalid read count did not terminate observation")
			}
		})
	}
}

func TestGuestNativeRouteReadDataWithFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	data := guestProcRouteTestTable(
		guestProcRouteTestDefault,
	)

	f.resource.source = guestRouteReaderTestReadFunc(
		func(target []byte) (int, error) {
			return copy(target, data),
				errGuestRouteReaderTestRead
		},
	)

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestRead,
	)

	if f.resource.readCalls != 1 ||
		f.resource.closeCalls != 1 {
		t.Fatal("data with failure did not terminate observation")
	}
}

func TestGuestNativeRouteReadMixedEOF(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	data := guestProcRouteTestTable(
		guestProcRouteTestDefault,
	)

	f.resource.source = guestRouteReaderTestReadFunc(
		func(target []byte) (int, error) {
			return copy(target, data), errors.Join(
				io.EOF,
				errGuestRouteReaderTestRead,
			)
		},
	)

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestRead,
		io.EOF,
	)

	if f.resource.readCalls != 1 ||
		f.resource.closeCalls != 1 {
		t.Fatal("mixed EOF incorrectly established observation")
	}
}

func TestGuestNativeRouteReadAcquisitionAndCloseFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.openError = errGuestRouteReaderTestOpen
	f.resource.closeError = errGuestRouteReaderTestClose

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestOpen,
		errGuestRouteReaderTestClose,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("inconsistent acquisition cleanup failed")
	}
}

func TestGuestNativeRouteReadCancellationWithFailures(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.resource.source = iotest.ErrReader(
		errGuestRouteReaderTestRead,
	)

	f.resource.afterRead = cancel
	f.resource.closeError = errGuestRouteReaderTestClose

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestRead,
		errGuestRouteReaderTestClose,
		context.Canceled,
	)

	if f.resource.readCalls != 1 ||
		f.resource.closeCalls != 1 {
		t.Fatal("combined cancellation did not release resource")
	}
}

func TestGuestNativeRouteReadExpiredDeadline(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithDeadline(
		t.Context(),
		time.Now().Add(-time.Second),
	)
	defer cancel()

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		context.DeadlineExceeded,
	)

	if f.openCalls != 0 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 0 {
		t.Fatal("expired observation acquired resources")
	}
}

func TestGuestNativeRouteReadCancelledAcquisitionFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.missing = true
	f.openError = errGuestRouteReaderTestOpen
	f.afterOpen = cancel

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestOpen,
		context.Canceled,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 0 {
		t.Fatal("failed acquisition performed resource operations")
	}
}

func TestGuestNativeRouteReadCancelledReader(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	reader := guestProcRouteReader{
		ctx:    ctx,
		source: f.resource,
	}

	var buffer [8]byte

	n, err := reader.Read(buffer[:])

	if n != 0 ||
		!errors.Is(err, context.Canceled) ||
		f.resource.readCalls != 0 {
		t.Fatalf("cancelled reader performed I/O: %d, %v", n, err)
	}
}

func TestGuestNativeRouteReadNativeByteOrderBinding(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	observed, err := readGuestProcRoutesWith(
		t.Context(),
		f.open,
		binary.LittleEndian,
	)

	if err != nil ||
		len(observed) != 1 ||
		observed[0] != guestRouteTestObservation() ||
		f.resource.closeCalls != 1 {
		t.Fatalf("incorrect route reader parser binding: %+v, %v", observed, err)
	}
}
