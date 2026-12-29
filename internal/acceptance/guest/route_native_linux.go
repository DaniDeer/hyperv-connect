//go:build linux

package guest

import (
	"context"
	"encoding/binary"
	"io"
	"os"
)

const guestNativeRoutePath = "/proc/net/route"

// openNativeGuestRouteTable acquires the fixed Linux IPv4
// main routing table exclusively for read-only observation.
func openNativeGuestRouteTable() (io.ReadCloser, error) {
	file, err := os.Open(guestNativeRoutePath)
	if err != nil {
		return nil, err
	}

	return file, nil
}

// observeGuestRoutes reads the native Linux routing table
// using the bounded route reader and native byte order.
func observeGuestRoutes(
	ctx context.Context,
) ([]guestRouteObservation, error) {
	return readGuestProcRoutesWith(
		ctx,
		openNativeGuestRouteTable,
		binary.NativeEndian,
	)
}
