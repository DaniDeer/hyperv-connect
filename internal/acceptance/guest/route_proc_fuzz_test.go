package guest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
)

// FuzzGuestProcRoutesParse verifies that arbitrary route
// table input cannot establish partial or invalid observations.
func FuzzGuestProcRoutesParse(f *testing.F) {
	f.Add(
		guestProcRouteTestTable(),
		false,
	)

	f.Add(
		guestProcRouteTestTable(
			guestProcRouteTestDefault,
		),
		false,
	)

	f.Add(
		guestProcRouteTestTable(
			guestProcRouteTestDirect,
			guestProcRouteTestDefault,
		),
		false,
	)

	f.Add(
		guestProcRouteTestTable(
			"hvconnect0 00000000 C0A87F01 0003 0 0 100 00000000 0 0 0",
		),
		true,
	)

	f.Add(
		guestProcRouteTestTable(
			guestProcRouteTestDefault,
			"malformed route",
		),
		false,
	)

	f.Add(
		[]byte(guestProcRouteTestHeader),
		false,
	)

	f.Add(
		[]byte{0, 1, 2, 255},
		true,
	)

	f.Add(
		[]byte{},
		false,
	)

	f.Fuzz(func(t *testing.T, data []byte, bigEndian bool) {
		var order binary.ByteOrder = binary.LittleEndian

		if bigEndian {
			order = binary.BigEndian
		}

		original := bytes.Clone(data)

		observed, err := parseGuestProcRoutes(
			data,
			order,
		)

		if !bytes.Equal(data, original) {
			t.Fatal("route parser modified fuzz input")
		}

		if err != nil {
			if !errors.Is(err, errGuestRouteObservationUnavailable) {
				t.Fatalf("unexpected parser error: %v", err)
			}

			if observed != nil {
				t.Fatal("failed parser returned partial observations")
			}

			return
		}

		if len(data) == 0 ||
			len(data) > guestProcRouteMaxBytes ||
			data[len(data)-1] != '\n' ||
			bytes.IndexByte(data, 0) >= 0 {
			t.Fatal("invalid input produced successful observation")
		}

		expectedRows := bytes.Count(
			data,
			[]byte{'\n'},
		) - 1

		if len(observed) != expectedRows {
			t.Fatalf(
				"incomplete route observation: got %d, want %d",
				len(observed), expectedRows,
			)
		}

		for _, route := range observed {
			if !route.valid() ||
				route.destination != route.destination.Masked() ||
				!route.destination.Addr().Is4() ||
				!route.gateway.Is4() {
				t.Fatalf("successful parser returned invalid route: %+v", route)
			}
		}

		repeated, err := parseGuestProcRoutes(
			original,
			order,
		)

		if err != nil ||
			!slices.Equal(observed, repeated) {
			t.Fatalf("nondeterministic route observation: %v", err)
		}
	})
}

// FuzzGuestProcRoutesRoundTrip generates valid route
// observations independently of the production parser.
//
// The expected route retains its original IPv4 identity,
// canonical prefix, and independently selected flags.
func FuzzGuestProcRoutesRoundTrip(f *testing.F) {
	f.Add(
		uint32(0),
		uint8(0),
		uint32(0xC0A87F01),
		false,
		true,
		true,
		false,
	)

	f.Add(
		uint32(0xC0A87F02),
		uint8(24),
		uint32(0),
		false,
		false,
		true,
		false,
	)

	f.Add(
		uint32(0xC0A87F02),
		uint8(32),
		uint32(0),
		true,
		false,
		true,
		false,
	)

	f.Add(
		uint32(0),
		uint8(0),
		uint32(0xC0A87F01),
		true,
		true,
		false,
		true,
	)

	f.Add(
		uint32(0xFFFFFFFF),
		uint8(255),
		uint32(0xE0000001),
		true,
		true,
		true,
		true,
	)

	f.Fuzz(func(
		t *testing.T,
		destinationValue uint32,
		prefixValue uint8,
		gatewayValue uint32,
		bigEndian bool,
		viaGateway bool,
		active bool,
		rejected bool,
	) {
		var destinationBytes [4]byte
		var gatewayBytes [4]byte

		binary.BigEndian.PutUint32(
			destinationBytes[:],
			destinationValue,
		)

		binary.BigEndian.PutUint32(
			gatewayBytes[:],
			gatewayValue,
		)

		prefixLength := int(prefixValue % 33)

		destination := netip.PrefixFrom(
			netip.AddrFrom4(destinationBytes),
			prefixLength,
		).Masked()

		gateway := netip.AddrFrom4(gatewayBytes)

		if !viaGateway {
			gateway = netip.IPv4Unspecified()
		} else if gateway.IsUnspecified() ||
			gateway.IsMulticast() {
			gateway = netip.MustParseAddr("192.168.127.1")
		}

		expected := guestRouteObservation{
			interfaceName: "hvconnect0",
			destination:   destination,
			gateway:       gateway,
			active:        active,
			viaGateway:    viaGateway,
			rejected:      rejected,
		}

		var order binary.ByteOrder = binary.LittleEndian

		if bigEndian {
			order = binary.BigEndian
		}

		canonicalDestination := destination.Addr().As4()
		canonicalGateway := gateway.As4()

		mask := net.CIDRMask(
			prefixLength,
			32,
		)

		// These are independent Linux route-format fixtures,
		// not flags imported from the production parser.
		flags := uint16(0)

		if active {
			flags |= 0x0001
		}

		if viaGateway {
			flags |= 0x0002
		}

		if rejected {
			flags |= 0x0200
		}

		if prefixLength == 32 {
			flags |= 0x0004
		}

		row := fmt.Sprintf(
			"hvconnect0\t%08X\t%08X\t%04X\t0\t0\t100\t%08X\t0\t0\t0",
			order.Uint32(canonicalDestination[:]),
			order.Uint32(canonicalGateway[:]),
			flags,
			order.Uint32(mask),
		)

		observed, err := parseGuestProcRoutes(
			guestProcRouteTestTable(row),
			order,
		)

		if err != nil ||
			!slices.Equal(
				observed,
				[]guestRouteObservation{expected},
			) {
			t.Fatalf(
				"valid route round trip: got %+v, want %+v, err=%v",
				observed, expected, err,
			)
		}

		settings := guestInterfaceTestSettings()

		shouldMatch := expected.destination.Bits() == 0 &&
			expected.gateway == settings.Gateway.Address &&
			active &&
			viaGateway &&
			!rejected

		err = validateGuestRoute(
			settings,
			observed,
		)

		if shouldMatch {
			if err != nil {
				t.Fatalf("valid default route rejected: %v", err)
			}
		} else if !errors.Is(
			err,
			errGuestDefaultRouteUnavailable,
		) {
			t.Fatalf("unexpected default route result: %v", err)
		}
	})
}
