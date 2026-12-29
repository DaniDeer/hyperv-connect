package guest

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func writeGuestServiceCaptureFixture(
	t *testing.T,
	capture *guestServiceStateCapture,
	data []byte,
) {
	t.Helper()

	count, err := capture.Write(data)

	if count != len(data) || err != nil {
		t.Fatalf(
			"capture write: count=%d want=%d error=%v",
			count,
			len(data),
			err,
		)
	}
}

func assertGuestServiceCaptureSnapshot(
	t *testing.T,
	capture *guestServiceStateCapture,
	expected []byte,
) {
	t.Helper()

	actual, err := capture.snapshot()

	if err != nil || !bytes.Equal(actual, expected) {
		t.Fatalf(
			"capture snapshot: size=%d want=%d error=%v",
			len(actual),
			len(expected),
			err,
		)
	}
}

func assertGuestServiceCaptureOverflow(
	t *testing.T,
	capture *guestServiceStateCapture,
) {
	t.Helper()

	data, err := capture.snapshot()

	if data != nil || !errors.Is(
		err,
		errGuestServiceOutputTooLarge,
	) {
		t.Fatalf(
			"overflow snapshot: size=%d error=%v",
			len(data),
			err,
		)
	}
}

func TestGuestServiceStateCaptureSizeContract(t *testing.T) {
	if guestServiceStateMaxBytes != 4096 {
		t.Fatal("service state output size contract changed")
	}
}

func TestGuestServiceStateCaptureEmpty(t *testing.T) {
	var capture guestServiceStateCapture

	assertGuestServiceCaptureSnapshot(t, &capture, nil)
}

func TestGuestServiceStateCaptureSingleWrite(t *testing.T) {
	var capture guestServiceStateCapture

	data := []byte(
		"LoadState=loaded\n" +
			"ActiveState=inactive\n" +
			"SubState=dead\n" +
			"Result=success\n",
	)

	writeGuestServiceCaptureFixture(t, &capture, data)

	assertGuestServiceCaptureSnapshot(t, &capture, data)
}

func TestGuestServiceStateCaptureFragmented(t *testing.T) {
	var capture guestServiceStateCapture

	for _, part := range []string{
		"LoadState=",
		"loaded\nActive",
		"State=inactive\n",
		"SubState=dead\n",
		"Result=success\n",
	} {
		writeGuestServiceCaptureFixture(
			t,
			&capture,
			[]byte(part),
		)
	}

	assertGuestServiceCaptureSnapshot(
		t,
		&capture,
		[]byte(
			"LoadState=loaded\n"+
				"ActiveState=inactive\n"+
				"SubState=dead\n"+
				"Result=success\n",
		),
	)
}

func TestGuestServiceStateCaptureEmptyWrites(t *testing.T) {
	var capture guestServiceStateCapture

	writeGuestServiceCaptureFixture(t, &capture, nil)

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		[]byte("state"),
	)

	writeGuestServiceCaptureFixture(t, &capture, []byte{})

	assertGuestServiceCaptureSnapshot(
		t,
		&capture,
		[]byte("state"),
	)
}

func TestGuestServiceStateCaptureExactSize(t *testing.T) {
	var capture guestServiceStateCapture

	data := bytes.Repeat([]byte{'a'}, 4096)

	writeGuestServiceCaptureFixture(t, &capture, data)

	assertGuestServiceCaptureSnapshot(t, &capture, data)
}

func TestGuestServiceStateCaptureExactFragmentedSize(t *testing.T) {
	var capture guestServiceStateCapture

	var expected []byte

	for index := range 16 {
		part := bytes.Repeat(
			[]byte("abcdefghijklmnop"[index:index+1]),
			256,
		)

		writeGuestServiceCaptureFixture(t, &capture, part)

		expected = append(expected, part...)
	}

	if len(expected) != 4096 {
		t.Fatal("invalid fixture size")
	}

	assertGuestServiceCaptureSnapshot(t, &capture, expected)
}

func TestGuestServiceStateCaptureOversizedWrite(t *testing.T) {
	var capture guestServiceStateCapture

	data := bytes.Repeat([]byte{'b'}, 4097)

	writeGuestServiceCaptureFixture(t, &capture, data)

	assertGuestServiceCaptureOverflow(t, &capture)
}

func TestGuestServiceStateCaptureFragmentedOverflow(t *testing.T) {
	var capture guestServiceStateCapture

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		bytes.Repeat([]byte{'a'}, 4095),
	)

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		[]byte("bc"),
	)

	assertGuestServiceCaptureOverflow(t, &capture)
}

func TestGuestServiceStateCaptureOverflowAfterExactSize(t *testing.T) {
	var capture guestServiceStateCapture

	data := bytes.Repeat([]byte{'a'}, 4096)

	writeGuestServiceCaptureFixture(t, &capture, data)

	assertGuestServiceCaptureSnapshot(t, &capture, data)

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		[]byte{'b'},
	)

	assertGuestServiceCaptureOverflow(t, &capture)
}

func TestGuestServiceStateCaptureStickyOverflow(t *testing.T) {
	var capture guestServiceStateCapture

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		bytes.Repeat([]byte{'x'}, 4097),
	)

	assertGuestServiceCaptureOverflow(t, &capture)

	for _, data := range [][]byte{
		nil,
		[]byte("additional output"),
		bytes.Repeat([]byte{'z'}, 4096),
		[]byte("Result=success\n"),
	} {
		writeGuestServiceCaptureFixture(
			t,
			&capture,
			data,
		)

		assertGuestServiceCaptureOverflow(t, &capture)
	}
}

func TestGuestServiceStateCaptureInputOwnership(t *testing.T) {
	var capture guestServiceStateCapture

	data := []byte("original output")

	writeGuestServiceCaptureFixture(t, &capture, data)

	data[0] = 'X'

	assertGuestServiceCaptureSnapshot(
		t,
		&capture,
		[]byte("original output"),
	)
}

func TestGuestServiceStateCaptureSnapshotOwnership(t *testing.T) {
	var capture guestServiceStateCapture

	data := []byte("original output")

	writeGuestServiceCaptureFixture(t, &capture, data)

	first, err := capture.snapshot()
	if err != nil {
		t.Fatal(err)
	}

	first[0] = 'X'

	assertGuestServiceCaptureSnapshot(t, &capture, data)
}

func TestGuestServiceStateCaptureSnapshotAfterWrite(t *testing.T) {
	var capture guestServiceStateCapture

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		[]byte("first"),
	)

	first, err := capture.snapshot()
	if err != nil {
		t.Fatal(err)
	}

	writeGuestServiceCaptureFixture(
		t,
		&capture,
		[]byte(" second"),
	)

	if string(first) != "first" {
		t.Fatalf("previous snapshot changed: %q", first)
	}

	assertGuestServiceCaptureSnapshot(
		t,
		&capture,
		[]byte("first second"),
	)
}

func TestGuestServiceStateCaptureIndependentInstances(t *testing.T) {
	var first, second guestServiceStateCapture

	writeGuestServiceCaptureFixture(
		t,
		&first,
		[]byte("first"),
	)

	writeGuestServiceCaptureFixture(
		t,
		&second,
		[]byte("second"),
	)

	writeGuestServiceCaptureFixture(
		t,
		&first,
		bytes.Repeat([]byte{'x'}, 4096),
	)

	assertGuestServiceCaptureOverflow(t, &first)

	assertGuestServiceCaptureSnapshot(
		t,
		&second,
		[]byte("second"),
	)
}

func TestGuestServiceStateCaptureWriterContract(t *testing.T) {
	var capture guestServiceStateCapture

	var writer io.Writer = &capture

	data := bytes.Repeat([]byte{'x'}, 8192)

	count, err := io.Copy(
		writer,
		bytes.NewReader(data),
	)

	if err != nil || count != int64(len(data)) {
		t.Fatalf(
			"output consumption: count=%d error=%v",
			count,
			err,
		)
	}

	assertGuestServiceCaptureOverflow(t, &capture)
}

func TestGuestServiceStateCaptureNilReceiver(t *testing.T) {
	var capture *guestServiceStateCapture

	n, err := capture.Write([]byte("invalid"))

	if n != 0 || !errors.Is(
		err,
		errGuestServiceStateUnavailable,
	) {
		t.Fatalf("nil capture write: count=%d error=%v", n, err)
	}

	data, err := capture.snapshot()

	if data != nil || !errors.Is(
		err,
		errGuestServiceStateUnavailable,
	) {
		t.Fatalf("nil capture snapshot: data=%q error=%v", data, err)
	}
}
