package guest

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

const (
	guestProcRouteMaxBytes   = 1024 * 1024
	guestProcRouteFieldCount = 11

	guestProcRouteFlagUp      = 0x0001
	guestProcRouteFlagGateway = 0x0002
	guestProcRouteFlagReject  = 0x0200
)

// validGuestProcRouteByteOrder permits the standard
// byte orders used by native Linux route observations.
func validGuestProcRouteByteOrder(order binary.ByteOrder) bool {
	switch order {
	case binary.LittleEndian, binary.BigEndian, binary.NativeEndian:
		return true
	default:
		return false
	}
}

// decodeGuestProcRouteIPv4 converts the kernel's hexadecimal
// native integer representation into IPv4 network-order bytes.
func decodeGuestProcRouteIPv4(
	value string,
	order binary.ByteOrder,
) ([4]byte, error) {
	var encoded [4]byte
	var decoded [4]byte

	if len(value) != hex.EncodedLen(len(encoded)) ||
		!validGuestProcRouteByteOrder(order) {
		return decoded, errGuestRouteObservationUnavailable
	}

	if _, err := hex.Decode(
		encoded[:],
		[]byte(value),
	); err != nil {
		return decoded, errGuestRouteObservationUnavailable
	}

	order.PutUint32(
		decoded[:],
		binary.BigEndian.Uint32(encoded[:]),
	)

	return decoded, nil
}

// validGuestProcRouteHeader verifies the kernel's expected
// IPv4 main routing table column layout.
func validGuestProcRouteHeader(header string) bool {
	expected := []string{
		"Iface",
		"Destination",
		"Gateway",
		"Flags",
		"RefCnt",
		"Use",
		"Metric",
		"Mask",
		"MTU",
		"Window",
		"IRTT",
	}

	return slices.Equal(
		strings.Fields(header),
		expected,
	)
}

// parseGuestProcRouteRow converts one complete routing
// table row into a typed IPv4 route observation.
func parseGuestProcRouteRow(
	row string,
	order binary.ByteOrder,
) (guestRouteObservation, error) {
	fields := strings.Fields(row)

	if len(fields) != guestProcRouteFieldCount {
		return guestRouteObservation{},
			errGuestRouteObservationUnavailable
	}

	destination, err := decodeGuestProcRouteIPv4(
		fields[1],
		order,
	)
	if err != nil {
		return guestRouteObservation{}, err
	}

	gateway, err := decodeGuestProcRouteIPv4(
		fields[2],
		order,
	)
	if err != nil {
		return guestRouteObservation{}, err
	}

	mask, err := decodeGuestProcRouteIPv4(
		fields[7],
		order,
	)
	if err != nil {
		return guestRouteObservation{}, err
	}

	ones, bits := net.IPMask(mask[:]).Size()

	if bits != 32 {
		return guestRouteObservation{},
			errGuestRouteObservationUnavailable
	}

	if len(fields[3]) < 4 ||
		len(fields[3]) > 8 {
		return guestRouteObservation{},
			errGuestRouteObservationUnavailable
	}

	flags, err := strconv.ParseUint(
		fields[3],
		16,
		32,
	)
	if err != nil {
		return guestRouteObservation{},
			errGuestRouteObservationUnavailable
	}

	// Validate the remaining numeric columns without
	// using them to establish routing preference.
	for _, index := range []int{4, 5, 6, 8, 9, 10} {
		if _, err := strconv.ParseInt(
			fields[index],
			10,
			64,
		); err != nil {
			return guestRouteObservation{},
				errGuestRouteObservationUnavailable
		}
	}

	observed := guestRouteObservation{
		interfaceName: fields[0],
		destination: netip.PrefixFrom(
			netip.AddrFrom4(destination),
			ones,
		),
		gateway:    netip.AddrFrom4(gateway),
		active:     flags&guestProcRouteFlagUp != 0,
		viaGateway: flags&guestProcRouteFlagGateway != 0,
		rejected:   flags&guestProcRouteFlagReject != 0,
	}

	if !observed.valid() {
		return guestRouteObservation{},
			errGuestRouteObservationUnavailable
	}

	return observed, nil
}

// parseGuestProcRoutes decodes a complete and bounded Linux
// IPv4 main routing table observation.
//
// Route address fields use the native byte representation
// of the originating Linux system.
//
// Invalid or incomplete input must not return partial routes.
func parseGuestProcRoutes(
	data []byte,
	order binary.ByteOrder,
) ([]guestRouteObservation, error) {
	if len(data) == 0 ||
		len(data) > guestProcRouteMaxBytes ||
		data[len(data)-1] != '\n' ||
		bytes.IndexByte(data, 0) >= 0 ||
		!validGuestProcRouteByteOrder(order) {
		return nil, errGuestRouteObservationUnavailable
	}

	header, remaining, _ := strings.Cut(
		string(data),
		"\n",
	)

	if !validGuestProcRouteHeader(header) {
		return nil, errGuestRouteObservationUnavailable
	}

	var observed []guestRouteObservation

	for remaining != "" {
		var row string

		row, remaining, _ = strings.Cut(
			remaining,
			"\n",
		)

		route, err := parseGuestProcRouteRow(
			row,
			order,
		)
		if err != nil {
			return nil, err
		}

		observed = append(observed, route)
	}

	return observed, nil
}
