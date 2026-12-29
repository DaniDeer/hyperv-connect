package guest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestGuestProcRoutesNativeByteOrder(t *testing.T) {
	row := guestProcRouteTestDefault

	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		row = strings.Replace(
			row,
			"017FA8C0",
			"C0A87F01",
			1,
		)
	}

	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(row),
		binary.NativeEndian,
	)

	if err != nil ||
		!slices.Equal(
			observed,
			[]guestRouteObservation{
				guestRouteTestObservation(),
			},
		) {
		t.Fatalf("native byte-order observation: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesIPv4DecodingBoundaries(t *testing.T) {
	cases := []struct {
		encoded  string
		order    binary.ByteOrder
		expected string
	}{
		{
			encoded:  "00000000",
			order:    binary.LittleEndian,
			expected: "0.0.0.0",
		},
		{
			encoded:  "FFFFFFFF",
			order:    binary.BigEndian,
			expected: "255.255.255.255",
		},
		{
			encoded:  "0100007f",
			order:    binary.LittleEndian,
			expected: "127.0.0.1",
		},
		{
			encoded:  "7F000001",
			order:    binary.BigEndian,
			expected: "127.0.0.1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.encoded, func(t *testing.T) {
			decoded, err := decodeGuestProcRouteIPv4(
				tc.encoded,
				tc.order,
			)

			if err != nil ||
				netip.AddrFrom4(decoded) !=
					netip.MustParseAddr(tc.expected) {
				t.Fatalf("IPv4 decoding: %v, %v", decoded, err)
			}
		})
	}
}

func TestGuestProcRoutesInvalidIPv4Encoding(t *testing.T) {
	cases := []string{
		"",
		"0000000",
		"000000000",
		"0000000Z",
		"0x000001",
		"+0000001",
	}

	for _, encoded := range cases {
		t.Run(encoded, func(t *testing.T) {
			decoded, err := decodeGuestProcRouteIPv4(
				encoded,
				binary.LittleEndian,
			)

			if !errors.Is(err, errGuestRouteObservationUnavailable) ||
				decoded != ([4]byte{}) {
				t.Fatalf("invalid IPv4 encoding accepted: %v, %v", decoded, err)
			}
		})
	}

	decoded, err := decodeGuestProcRouteIPv4(
		"00000000",
		nil,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		decoded != ([4]byte{}) {
		t.Fatalf("missing byte order accepted: %v, %v", decoded, err)
	}
}

func TestGuestProcRoutesInvalidFlagWidth(t *testing.T) {
	for _, flags := range []string{
		"003",
		"000000003",
		"+003",
		"0x03",
	} {
		t.Run(flags, func(t *testing.T) {
			row := strings.Replace(
				guestProcRouteTestDefault,
				"\t0003\t",
				"\t"+flags+"\t",
				1,
			)

			observed, err := parseGuestProcRoutes(
				guestProcRouteTestTable(row),
				binary.LittleEndian,
			)

			if !errors.Is(err, errGuestRouteObservationUnavailable) ||
				observed != nil {
				t.Fatalf("invalid flags accepted: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestProcRoutesInvalidMaskEncoding(t *testing.T) {
	row := "hvconnect0 00000000 017FA8C0 0003 0 0 0 0000000G 0 0 0"

	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(row),
		binary.LittleEndian,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		observed != nil {
		t.Fatalf("invalid mask encoding accepted: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesInvalidGatewayEncoding(t *testing.T) {
	row := "hvconnect0 00000000 017FA8CZ 0003 0 0 0 00000000 0 0 0"

	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(row),
		binary.LittleEndian,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		observed != nil {
		t.Fatalf("invalid gateway encoding accepted: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesExactSizeBoundary(t *testing.T) {
	data := []byte(
		guestProcRouteTestHeader +
			strings.Repeat(
				" ",
				guestProcRouteMaxBytes-len(guestProcRouteTestHeader)-1,
			) +
			"\n",
	)

	if len(data) != guestProcRouteMaxBytes {
		t.Fatal("incorrect exact-size route fixture")
	}

	observed, err := parseGuestProcRoutes(
		data,
		binary.LittleEndian,
	)

	if err != nil ||
		len(observed) != 0 {
		t.Fatalf("exact-size route observation: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesInputIsolation(t *testing.T) {
	data := guestProcRouteTestTable(
		guestProcRouteTestDefault,
	)

	original := bytes.Clone(data)

	observed, err := parseGuestProcRoutes(
		data,
		binary.LittleEndian,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data, original) {
		t.Fatal("route parser modified input")
	}

	clear(data)

	if !slices.Equal(
		observed,
		[]guestRouteObservation{
			guestRouteTestObservation(),
		},
	) {
		t.Fatalf("published routes alias mutable input: %+v", observed)
	}
}
