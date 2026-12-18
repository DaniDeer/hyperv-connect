//go:build windows

package transport

import (
	"errors"
	"net"
	"syscall"
)

// IsHVSockReadAbort identifies an aborted native Hyper-V
// socket read. The caller must independently establish
// whether local transport shutdown has been initiated.
func IsHVSockReadAbort(err error) bool {
	var operation *net.OpError

	return errors.As(err, &operation) &&
		operation.Op == "read" &&
		operation.Net == "hvsock" &&
		errors.Is(operation.Err, syscall.WSAECONNABORTED)
}
