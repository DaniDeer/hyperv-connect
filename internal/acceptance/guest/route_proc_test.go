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

const guestProcRouteTestHeader = "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT"

const guestProcRouteTestDefault = "hvconnect0\t00000000\t017FA8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0"

const guestProcRouteTestDirect = "hvconnect0\t007FA8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0"

func guestProcRouteTestTable(rows ...string) []byte {
	table := guestProcRouteTestHeader + "\n"

	if len(rows) != 0 {
		table += strings.Join(rows, "\n") + "\n"
	}

	return []byte(table)
}

func TestGuestProcRoutesSizeContract(t *testing.T) {
	if guestProcRouteMaxBytes != 1024*1024 {
		t.Fatalf(
			"unexpected route observation size limit: %d",
			guestProcRouteMaxBytes,
		)
	}
}

func TestGuestProcRoutesValidDefault(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(guestProcRouteTestDefault),
		binary.LittleEndian,
	)

	expected := []guestRouteObservation{
		guestRouteTestObservation(),
	}

	if err != nil ||
		!slices.Equal(observed, expected) {
		t.Fatalf("default route observation: %+v, %v", observed, err)
	}

	if err := validateGuestRoute(
		guestInterfaceTestSettings(),
		observed,
	); err != nil {
		t.Fatalf("parsed default route validation failed: %v", err)
	}
}

func TestGuestProcRoutesMultipleRoutes(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(
			"eth0\t00000000\t0100000A\t0003\t0\t0\t10\t00000000\t0\t0\t0",
			guestProcRouteTestDirect,
			guestProcRouteTestDefault,
		),
		binary.LittleEndian,
	)

	expected := []guestRouteObservation{
		{
			interfaceName: "eth0",
			destination:   netip.MustParsePrefix("0.0.0.0/0"),
			gateway:       netip.MustParseAddr("10.0.0.1"),
			active:        true,
			viaGateway:    true,
		},
		{
			interfaceName: "hvconnect0",
			destination:   netip.MustParsePrefix("192.168.127.0/24"),
			gateway:       netip.IPv4Unspecified(),
			active:        true,
		},
		guestRouteTestObservation(),
	}

	if err != nil ||
		!slices.Equal(observed, expected) {
		t.Fatalf("multiple route observation: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesBigEndian(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(
			"hvconnect0\t00000000\tC0A87F01\t0003\t0\t0\t100\t00000000\t0\t0\t0",
			"hvconnect0\tC0A87F00\t00000000\t0001\t0\t0\t100\tFFFFFF00\t0\t0\t0",
		),
		binary.BigEndian,
	)

	expected := []guestRouteObservation{
		guestRouteTestObservation(),
		{
			interfaceName: "hvconnect0",
			destination:   netip.MustParsePrefix("192.168.127.0/24"),
			gateway:       netip.IPv4Unspecified(),
			active:        true,
		},
	}

	if err != nil ||
		!slices.Equal(observed, expected) {
		t.Fatalf("big-endian route observation: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesFlags(t *testing.T) {
	cases := []struct {
		flags    string
		active   bool
		rejected bool
	}{
		{
			flags:  "0003",
			active: true,
		},
		{
			flags: "0002",
		},
		{
			flags:    "0203",
			active:   true,
			rejected: true,
		},
		{
			flags:    "0202",
			rejected: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.flags, func(t *testing.T) {
			row := strings.Replace(
				guestProcRouteTestDefault,
				"\t0003\t",
				"\t"+tc.flags+"\t",
				1,
			)

			observed, err := parseGuestProcRoutes(
				guestProcRouteTestTable(row),
				binary.LittleEndian,
			)

			expected := guestRouteTestObservation()

			expected.active = tc.active
			expected.rejected = tc.rejected

			if err != nil ||
				!slices.Equal(
					observed,
					[]guestRouteObservation{expected},
				) {
				t.Fatalf("route flag decoding: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestProcRoutesKernelWhitespace(t *testing.T) {
	data := []byte(
		guestProcRouteTestHeader + "   \n" +
			"hvconnect0  00000000\t017FA8C0  0003  " +
			"0\t0  100\t00000000  0  0  0   \n",
	)

	observed, err := parseGuestProcRoutes(
		data,
		binary.LittleEndian,
	)

	if err != nil ||
		!slices.Equal(
			observed,
			[]guestRouteObservation{
				guestRouteTestObservation(),
			},
		) {
		t.Fatalf("kernel whitespace rejected: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesHostDestination(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(
			"hvconnect0\t027FA8C0\t00000000\t0005\t0\t0\t0\tFFFFFFFF\t0\t0\t0",
		),
		binary.LittleEndian,
	)

	expected := []guestRouteObservation{
		{
			interfaceName: "hvconnect0",
			destination:   netip.MustParsePrefix("192.168.127.2/32"),
			gateway:       netip.IPv4Unspecified(),
			active:        true,
		},
	}

	if err != nil ||
		!slices.Equal(observed, expected) {
		t.Fatalf("host route observation: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesKernelRejectRoute(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(
			"*\t00000000\t00000000\t0201\t0\t0\t0\t00000000\t0\t0\t0",
		),
		binary.LittleEndian,
	)

	expected := []guestRouteObservation{
		{
			interfaceName: "*",
			destination:   netip.MustParsePrefix("0.0.0.0/0"),
			gateway:       netip.IPv4Unspecified(),
			active:        true,
			rejected:      true,
		},
	}

	if err != nil ||
		!slices.Equal(observed, expected) {
		t.Fatalf("kernel reject route observation: %+v, %v", observed, err)
	}

	if err := validateGuestRoute(
		guestInterfaceTestSettings(),
		observed,
	); !errors.Is(err, errGuestDefaultRouteUnavailable) {
		t.Fatalf("kernel reject route established default route: %v", err)
	}
}

func TestGuestProcRoutesEmptyTable(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(),
		binary.LittleEndian,
	)

	if err != nil ||
		len(observed) != 0 {
		t.Fatalf("valid empty route table: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesInvalidHeader(t *testing.T) {
	cases := [][]byte{
		nil,
		[]byte("\n"),
		[]byte("Iface Destination Gateway\n"),
		[]byte(
			strings.Replace(
				guestProcRouteTestHeader,
				"Destination",
				"Address",
				1,
			) + "\n",
		),
		[]byte(guestProcRouteTestHeader + "\tExtra\n"),
	}

	for i, data := range cases {
		observed, err := parseGuestProcRoutes(
			data,
			binary.LittleEndian,
		)

		if !errors.Is(err, errGuestRouteObservationUnavailable) ||
			observed != nil {
			t.Fatalf("invalid header %d accepted: %+v, %v", i, observed, err)
		}
	}
}

func TestGuestProcRoutesMalformedRows(t *testing.T) {
	cases := []struct {
		name string
		row  string
	}{
		{
			name: "missing fields",
			row:  "hvconnect0 00000000 017FA8C0",
		},
		{
			name: "additional field",
			row:  guestProcRouteTestDefault + "\t0",
		},
		{
			name: "invalid destination",
			row:  "hvconnect0 0000000G 017FA8C0 0003 0 0 100 00000000 0 0 0",
		},
		{
			name: "short gateway",
			row:  "hvconnect0 00000000 17FA8C0 0003 0 0 100 00000000 0 0 0",
		},
		{
			name: "invalid flags",
			row:  "hvconnect0 00000000 017FA8C0 ZZZZ 0 0 100 00000000 0 0 0",
		},
		{
			name: "invalid numeric column",
			row:  "hvconnect0 00000000 017FA8C0 0003 0 0 invalid 00000000 0 0 0",
		},
		{
			name: "noncontiguous mask",
			row:  "hvconnect0 007FA8C0 00000000 0001 0 0 100 00FF00FF 0 0 0",
		},
		{
			name: "noncanonical destination",
			row:  "hvconnect0 027FA8C0 00000000 0001 0 0 100 00FFFFFF 0 0 0",
		},
		{
			name: "missing gateway address",
			row:  "hvconnect0 00000000 00000000 0003 0 0 100 00000000 0 0 0",
		},
		{
			name: "missing gateway flag",
			row:  "hvconnect0 00000000 017FA8C0 0001 0 0 100 00000000 0 0 0",
		},
		{
			name: "multicast gateway",
			row:  "hvconnect0 00000000 010000E0 0003 0 0 100 00000000 0 0 0",
		},
		{
			name: "embedded NUL",
			row:  "hvconnect0\x00 00000000 017FA8C0 0003 0 0 100 00000000 0 0 0",
		},
		{
			name: "blank row",
			row:  "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed, err := parseGuestProcRoutes(
				guestProcRouteTestTable(
					guestProcRouteTestDefault,
					tc.row,
				),
				binary.LittleEndian,
			)

			if !errors.Is(err, errGuestRouteObservationUnavailable) ||
				observed != nil {
				t.Fatalf("malformed route accepted: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestProcRoutesIncompleteInput(t *testing.T) {
	data := guestProcRouteTestTable(
		guestProcRouteTestDefault,
	)

	data = data[:len(data)-1]

	observed, err := parseGuestProcRoutes(
		data,
		binary.LittleEndian,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		observed != nil {
		t.Fatalf("incomplete route table accepted: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesOversizedInput(t *testing.T) {
	data := bytes.Repeat(
		[]byte{' '},
		guestProcRouteMaxBytes+1,
	)

	observed, err := parseGuestProcRoutes(
		data,
		binary.LittleEndian,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		observed != nil {
		t.Fatalf("oversized route table accepted: %+v, %v", observed, err)
	}
}

func TestGuestProcRoutesInvalidByteOrder(t *testing.T) {
	observed, err := parseGuestProcRoutes(
		guestProcRouteTestTable(guestProcRouteTestDefault),
		nil,
	)

	if !errors.Is(err, errGuestRouteObservationUnavailable) ||
		observed != nil {
		t.Fatalf("invalid byte order accepted: %+v, %v", observed, err)
	}
}
