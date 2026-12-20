//go:build !windows

package transport

// IsHVSockReadAbort is false on platforms without the
// native Windows Hyper-V socket transport.
func IsHVSockReadAbort(_ error) bool {
	return false
}
