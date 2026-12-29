package guest

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

var (
	errGuestRouteReaderTestOpen = errors.New(
		"route resource acquisition failed",
	)

	errGuestRouteReaderTestRead = errors.New(
		"route resource read failed",
	)

	errGuestRouteReaderTestClose = errors.New(
		"route resource release failed",
	)
)

type guestRouteReaderTestResource struct {
	source     io.Reader
	readCalls  int
	bytesRead  int
	closeCalls int
	closeError error
	afterRead  func()
	afterClose func()
}

func (r *guestRouteReaderTestResource) Read(
	target []byte,
) (int, error) {
	r.readCalls++

	n, err := r.source.Read(target)

	r.bytesRead += n

	if r.afterRead != nil {
		r.afterRead()
	}

	return n, err
}

func (r *guestRouteReaderTestResource) Close() error {
	r.closeCalls++

	if r.afterClose != nil {
		r.afterClose()
	}

	return r.closeError
}

type guestRouteReaderTestFixture struct {
	resource  *guestRouteReaderTestResource
	missing   bool
	openError error
	openCalls int
	afterOpen func()
}

func newGuestRouteReaderTestFixture() *guestRouteReaderTestFixture {
	return &guestRouteReaderTestFixture{
		resource: &guestRouteReaderTestResource{
			source: strings.NewReader(
				string(guestProcRouteTestTable(
					guestProcRouteTestDefault,
				)),
			),
		},
	}
}

func (f *guestRouteReaderTestFixture) open() (io.ReadCloser, error) {
	f.openCalls++

	if f.afterOpen != nil {
		f.afterOpen()
	}

	if f.missing {
		return nil, f.openError
	}

	return f.resource, f.openError
}

func (f *guestRouteReaderTestFixture) observe(
	ctx context.Context,
) ([]guestRouteObservation, error) {
	return readGuestProcRoutesWith(
		ctx,
		f.open,
		binary.LittleEndian,
	)
}

func assertGuestRouteReaderFailure(
	t *testing.T,
	observed []guestRouteObservation,
	err error,
	expected ...error,
) {
	t.Helper()

	if observed != nil {
		t.Fatalf("failed reader published partial routes: %+v", observed)
	}

	for _, target := range expected {
		if !errors.Is(err, target) {
			t.Fatalf("missing reader failure %v in %v", target, err)
		}
	}
}

func TestGuestNativeRouteReadValid(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	observed, err := f.observe(t.Context())

	if err != nil ||
		!slices.Equal(
			observed,
			[]guestRouteObservation{
				guestRouteTestObservation(),
			},
		) ||
		f.openCalls != 1 ||
		f.resource.readCalls == 0 ||
		f.resource.closeCalls != 1 {
		t.Fatalf("native route observation: %+v, %v", observed, err)
	}
}

func TestGuestNativeRouteReadFragmented(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = iotest.OneByteReader(
		f.resource.source,
	)

	observed, err := f.observe(t.Context())

	if err != nil ||
		!slices.Equal(
			observed,
			[]guestRouteObservation{
				guestRouteTestObservation(),
			},
		) ||
		f.resource.readCalls < 2 ||
		f.resource.closeCalls != 1 {
		t.Fatalf("fragmented route observation: %+v, %v", observed, err)
	}
}

func TestGuestNativeRouteReadDataWithEOF(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = iotest.DataErrReader(
		f.resource.source,
	)

	observed, err := f.observe(t.Context())

	if err != nil ||
		!slices.Equal(
			observed,
			[]guestRouteObservation{
				guestRouteTestObservation(),
			},
		) ||
		f.resource.closeCalls != 1 {
		t.Fatalf("route data with EOF: %+v, %v", observed, err)
	}
}

func TestGuestNativeRouteReadEmptyTable(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = strings.NewReader(
		string(guestProcRouteTestTable()),
	)

	observed, err := f.observe(t.Context())

	if err != nil ||
		len(observed) != 0 ||
		f.resource.closeCalls != 1 {
		t.Fatalf("empty routing table observation: %+v, %v", observed, err)
	}
}

func TestGuestNativeRouteReadOpenFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.missing = true
	f.openError = errGuestRouteReaderTestOpen

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestOpen,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 0 {
		t.Fatal("failed acquisition performed resource operations")
	}
}

func TestGuestNativeRouteReadMissingResource(t *testing.T) {
	f := newGuestRouteReaderTestFixture()
	f.missing = true

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 0 {
		t.Fatal("missing acquisition performed resource operations")
	}
}

func TestGuestNativeRouteReadInconsistentAcquisition(t *testing.T) {
	f := newGuestRouteReaderTestFixture()
	f.openError = errGuestRouteReaderTestOpen

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestOpen,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("inconsistent acquisition not released")
	}
}

func TestGuestNativeRouteReadFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	// A valid prefix followed by an I/O failure must not
	// be mistaken for a complete routing table.
	f.resource.source = io.MultiReader(
		f.resource.source,
		iotest.ErrReader(errGuestRouteReaderTestRead),
	)

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestRead,
	)

	if f.resource.readCalls == 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("failed read did not release acquired resource")
	}
}

func TestGuestNativeRouteReadCloseFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.closeError = errGuestRouteReaderTestClose

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestClose,
	)

	if f.resource.readCalls == 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("incorrect route resource release")
	}
}

func TestGuestNativeRouteReadCombinedFailure(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = iotest.ErrReader(
		errGuestRouteReaderTestRead,
	)

	f.resource.closeError = errGuestRouteReaderTestClose

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		errGuestRouteReaderTestRead,
		errGuestRouteReaderTestClose,
	)

	if f.resource.closeCalls != 1 {
		t.Fatal("combined read failure did not release resource")
	}
}

func TestGuestNativeRouteReadMalformedTable(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = strings.NewReader(
		string(guestProcRouteTestTable(
			guestProcRouteTestDefault,
			"malformed route",
		)),
	)

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
	)

	if f.resource.readCalls == 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("parser failure did not release acquired resource")
	}
}

func TestGuestNativeRouteReadOversizedInput(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = strings.NewReader(
		strings.Repeat(
			"x",
			guestProcRouteMaxBytes+4096,
		),
	)

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
	)

	if f.resource.bytesRead != guestProcRouteMaxBytes+1 ||
		f.resource.closeCalls != 1 {
		t.Fatalf(
			"incorrect bounded consumption: bytes=%d, closes=%d",
			f.resource.bytesRead,
			f.resource.closeCalls,
		)
	}
}

func TestGuestNativeRouteReadExactSize(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	data := guestProcRouteTestHeader +
		strings.Repeat(
			" ",
			guestProcRouteMaxBytes-len(guestProcRouteTestHeader)-1,
		) +
		"\n"

	f.resource.source = strings.NewReader(data)

	observed, err := f.observe(t.Context())

	if err != nil ||
		len(observed) != 0 ||
		f.resource.bytesRead != guestProcRouteMaxBytes ||
		f.resource.closeCalls != 1 {
		t.Fatalf("exact-size route observation: %+v, %v", observed, err)
	}
}

type guestRouteReaderNoProgress struct{}

func (guestRouteReaderNoProgress) Read(
	_ []byte,
) (int, error) {
	return 0, nil
}

func TestGuestNativeRouteReadNoProgress(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	f.resource.source = guestRouteReaderNoProgress{}

	observed, err := f.observe(t.Context())

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		errGuestRouteObservationUnavailable,
		io.ErrNoProgress,
	)

	if f.resource.readCalls == 0 ||
		f.resource.readCalls > 100 ||
		f.resource.closeCalls != 1 {
		t.Fatal("unbounded read without progress")
	}
}

func TestGuestNativeRouteReadCancelledBeforeStart(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		context.Canceled,
	)

	if f.openCalls != 0 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 0 {
		t.Fatal("cancelled route observation acquired resources")
	}
}

func TestGuestNativeRouteReadCancelledAfterOpen(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.afterOpen = cancel

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		context.Canceled,
	)

	if f.openCalls != 1 ||
		f.resource.readCalls != 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("route observation continued after acquisition cancellation")
	}
}

func TestGuestNativeRouteReadCancelledDuringRead(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.resource.afterRead = cancel

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		context.Canceled,
	)

	if f.resource.readCalls != 1 ||
		f.resource.closeCalls != 1 {
		t.Fatal("route observation continued after read cancellation")
	}
}

func TestGuestNativeRouteReadCancelledDuringClose(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.resource.afterClose = cancel

	observed, err := f.observe(ctx)

	assertGuestRouteReaderFailure(
		t,
		observed,
		err,
		context.Canceled,
	)

	if f.resource.readCalls == 0 ||
		f.resource.closeCalls != 1 {
		t.Fatal("close cancellation did not invalidate observation")
	}
}

func TestGuestNativeRouteReadInvalidDependencies(t *testing.T) {
	f := newGuestRouteReaderTestFixture()

	cases := []struct {
		name  string
		ctx   context.Context
		open  guestProcRouteOpen
		order binary.ByteOrder
	}{
		{
			name:  "nil context",
			open:  f.open,
			order: binary.LittleEndian,
		},
		{
			name:  "nil acquisition",
			ctx:   t.Context(),
			order: binary.LittleEndian,
		},
		{
			name: "nil byte order",
			ctx:  t.Context(),
			open: f.open,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed, err := readGuestProcRoutesWith(
				tc.ctx,
				tc.open,
				tc.order,
			)

			assertGuestRouteReaderFailure(
				t,
				observed,
				err,
				errGuestRouteObservationUnavailable,
			)

			if f.openCalls != 0 ||
				f.resource.readCalls != 0 ||
				f.resource.closeCalls != 0 {
				t.Fatal("invalid dependencies acquired resources")
			}
		})
	}
}
